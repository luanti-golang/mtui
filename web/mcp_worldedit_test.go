package web_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"mtui/bridge"
	"mtui/types"
	"mtui/types/command"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	authdb "github.com/luanti-golang/mtdb/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
)

// fakeEngine answers lua commands on the bridge like the mtui mod does
type fakeEngine struct {
	lock    sync.Mutex
	codes   []string
	handler func(code string) *command.LuaResponse
}

func (e *fakeEngine) run(b *bridge.Bridge) {
	go func() {
		for {
			w := httptest.NewRecorder()
			b.HandleGet(w, httptest.NewRequest("GET", "http://", nil))
			var cmds []*bridge.CommandRequest
			if json.NewDecoder(w.Body).Decode(&cmds) != nil {
				continue
			}
			resps := []*bridge.CommandResponse{}
			for _, cmd := range cmds {
				if cmd.Type != command.COMMAND_LUA {
					continue
				}
				req := &command.LuaRequest{}
				if json.Unmarshal(cmd.Data, req) != nil {
					continue
				}
				e.lock.Lock()
				e.codes = append(e.codes, req.Code)
				handler := e.handler
				e.lock.Unlock()

				data, _ := json.Marshal(handler(req.Code))
				resps = append(resps, &bridge.CommandResponse{Type: cmd.Type, ID: cmd.ID, Data: data})
			}
			buf, _ := json.Marshal(resps)
			b.HandlePost(httptest.NewRecorder(), httptest.NewRequest("POST", "http://", bytes.NewBuffer(buf)))
		}
	}()
}

func (e *fakeEngine) set(handler func(code string) *command.LuaResponse) {
	e.lock.Lock()
	defer e.lock.Unlock()
	e.handler = handler
	e.codes = nil
}

func (e *fakeEngine) received() []string {
	e.lock.Lock()
	defer e.lock.Unlock()
	return append([]string{}, e.codes...)
}

func luaResult(v any) *command.LuaResponse {
	data, _ := json.Marshal(v)
	return &command.LuaResponse{Success: true, Result: data}
}

func TestMCPWorldeditTools(t *testing.T) {
	api, app := CreateTestApi(t)
	assert.NoError(t, app.Repos.FeatureRepository.Set(&types.Feature{Name: types.FEATURE_API, Enabled: true}))
	assert.NoError(t, app.Repos.FeatureRepository.Set(&types.Feature{Name: types.FEATURE_MCP, Enabled: true}))

	engine := &fakeEngine{}
	engine.set(func(code string) *command.LuaResponse { return luaResult(nil) })
	engine.run(app.Bridge)

	srv := httptest.NewServer(api.MCPHandler())
	defer srv.Close()

	// without the worldedit priv: tools hidden
	session := connectMCP(t, srv.URL, loginToken(t, api))
	tools, err := session.ListTools(context.Background(), nil)
	assert.NoError(t, err)
	for _, tool := range tools.Tools {
		assert.NotContains(t, tool.Name, "worldedit")
		assert.NotContains(t, tool.Name, "schematic")
	}
	session.Close()

	auth_entry, err := app.DBContext.Auth.GetByUsername("singleplayer")
	assert.NoError(t, err)
	assert.NoError(t, app.DBContext.Privs.Create(&authdb.PrivilegeEntry{ID: *auth_entry.ID, Privilege: types.PRIV_WORLDEDIT}))

	session = connectMCP(t, srv.URL, loginToken(t, api))
	defer session.Close()
	tools, err = session.ListTools(context.Background(), nil)
	assert.NoError(t, err)
	byName := map[string]*mcp.Tool{}
	for _, tool := range tools.Tools {
		byName[tool.Name] = tool
	}
	for _, name := range []string{"get_worldedit_pos", "read_schematic", "write_schematic"} {
		assert.NotNil(t, byName[name], name)
	}
	assert.True(t, byName["read_schematic"].Annotations.ReadOnlyHint)
	assert.True(t, *byName["write_schematic"].Annotations.DestructiveHint)
	assert.True(t, byName["write_schematic"].Annotations.IdempotentHint)

	// get_worldedit_pos: set
	engine.set(func(code string) *command.LuaResponse {
		return luaResult(map[string]any{"pos1": map[string]any{"x": 1.0, "y": -2, "z": 3}, "pos2": map[string]any{"x": 10, "y": 20, "z": 30}})
	})
	text, isErr := callMCP(t, session, "get_worldedit_pos", nil)
	assert.False(t, isErr, text)
	assert.JSONEq(t, `{"pos1":{"x":1,"y":-2,"z":3},"pos2":{"x":10,"y":20,"z":30}}`, text)
	codes := engine.received()
	if assert.Len(t, codes, 1) {
		assert.Contains(t, codes[0], `local name = "singleplayer"`)
	}

	// get_worldedit_pos: unset
	engine.set(func(code string) *command.LuaResponse { return luaResult(map[string]any{}) })
	text, isErr = callMCP(t, session, "get_worldedit_pos", nil)
	assert.False(t, isErr, text)
	assert.JSONEq(t, `{"pos1":null,"pos2":null}`, text)

	// read: two text blocks, no structured content, binary metadata as lua escapes
	// (the engine sends base64 without padding)
	schematic := "5:return {{name = \"default:chest\", x = 0, y = 0, z = 0, meta = {fields = {bin = \"\x80\xff\"}}}}"
	engine.set(func(code string) *command.LuaResponse {
		return luaResult(map[string]any{"data": base64.RawStdEncoding.EncodeToString([]byte(schematic)), "count": 1})
	})
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "read_schematic", Arguments: map[string]any{
		"pos1": map[string]any{"x": 10, "y": 0, "z": 0},
		"pos2": map[string]any{"x": 0, "y": 63, "z": -63},
	}})
	assert.NoError(t, err)
	assert.False(t, res.IsError)
	assert.Nil(t, res.StructuredContent)
	if assert.Len(t, res.Content, 2) {
		assert.JSONEq(t, `{"pos1":{"x":0,"y":0,"z":-63},"pos2":{"x":10,"y":63,"z":0},"count":1,"bytes":94}`, res.Content[0].(*mcp.TextContent).Text)
		assert.Equal(t, `5:return {{name = "default:chest", x = 0, y = 0, z = 0, meta = {fields = {bin = "\128\255"}}}}`, res.Content[1].(*mcp.TextContent).Text)
	}
	codes = engine.received()
	if assert.Len(t, codes, 1) {
		assert.Contains(t, codes[0], "vector.new(0, 0, -63), vector.new(10, 63, 0)")
	}

	// read: 65 nodes on an axis never reach the bridge, also with swapped positions
	engine.set(func(code string) *command.LuaResponse { return luaResult(nil) })
	for _, region := range [][2]map[string]any{
		{{"x": 0, "y": 0, "z": 0}, {"x": 64, "y": 0, "z": 0}},
		{{"x": 0, "y": 64, "z": 0}, {"x": 0, "y": 0, "z": 0}},
		{{"x": 0, "y": 0, "z": 31001}, {"x": 0, "y": 0, "z": 31000}},
	} {
		text, isErr = callMCP(t, session, "read_schematic", map[string]any{"pos1": region[0], "pos2": region[1]})
		assert.True(t, isErr, text)
	}
	assert.Empty(t, engine.received())

	// write: content is quoted, dry_run passed on
	content := "5:return {{name = \"default:sign_wall_wood\", x = 0, y = 0, z = 0, meta = {fields = {text = \"a \\\"quote\\\" and \\128\"}}}}"
	engine.set(func(code string) *command.LuaResponse {
		return luaResult(map[string]any{
			"pos1": map[string]any{"x": 5, "y": 6, "z": 7}, "pos2": map[string]any{"x": 5, "y": 6, "z": 7},
			"count": 1, "unknown_checked": true, "written": !strings.Contains(code, "local dry_run = true"),
		})
	})
	args := map[string]any{"origin": map[string]any{"x": 5, "y": 6, "z": 7}, "content": content, "dry_run": true}
	text, isErr = callMCP(t, session, "write_schematic", args)
	assert.False(t, isErr, text)
	assert.JSONEq(t, `{"pos1":{"x":5,"y":6,"z":7},"pos2":{"x":5,"y":6,"z":7},"count":1,"unknown_nodes":[],"written":false}`, text)
	codes = engine.received()
	if assert.Len(t, codes, 1) {
		assert.Contains(t, codes[0], "local data = "+bridge.QuoteLuaString(content))
		assert.Contains(t, codes[0], "local origin = vector.new(5, 6, 7)")
	}

	args["dry_run"] = false
	engine.lock.Lock()
	engine.codes = nil
	engine.lock.Unlock()
	text, isErr = callMCP(t, session, "write_schematic", args)
	assert.False(t, isErr, text)
	assert.Contains(t, text, `"written":true`)
	codes = engine.received()
	if assert.Len(t, codes, 1) {
		assert.Contains(t, codes[0], "local dry_run = false")
	}

	// write: unknown nodes reported, omitted if the engine can't check them
	engine.set(func(code string) *command.LuaResponse {
		return luaResult(map[string]any{"pos1": map[string]any{"x": 0, "y": 0, "z": 0}, "pos2": map[string]any{"x": 0, "y": 0, "z": 0},
			"count": 1, "unknown_nodes": []string{"mymod:thing"}, "unknown_checked": true})
	})
	text, isErr = callMCP(t, session, "write_schematic", map[string]any{"origin": map[string]any{"x": 0, "y": 0, "z": 0}, "content": "5:return {}", "dry_run": true})
	assert.False(t, isErr, text)
	assert.Contains(t, text, `"unknown_nodes":["mymod:thing"]`)
	engine.set(func(code string) *command.LuaResponse {
		return luaResult(map[string]any{"pos1": map[string]any{"x": 0, "y": 0, "z": 0}, "pos2": map[string]any{"x": 0, "y": 0, "z": 0}, "count": 1})
	})
	text, isErr = callMCP(t, session, "write_schematic", map[string]any{"origin": map[string]any{"x": 0, "y": 0, "z": 0}, "content": "5:return {}", "dry_run": true})
	assert.False(t, isErr, text)
	assert.NotContains(t, text, "unknown_nodes")

	// write: invalid content, too large content and bad coordinates never reach the bridge
	engine.set(func(code string) *command.LuaResponse { return luaResult(nil) })
	for _, a := range []map[string]any{
		{"origin": map[string]any{"x": 0, "y": 0, "z": 0}, "content": "5:while true do end"},
		{"origin": map[string]any{"x": 0, "y": 0, "z": 0}, "content": "4:return {}"},
		{"origin": map[string]any{"x": 0, "y": 0, "z": 0}, "content": "5:return {" + strings.Repeat(" ", 256*1024) + "}"},
		{"origin": map[string]any{"x": 0, "y": -31001, "z": 0}, "content": "5:return {}"},
	} {
		text, isErr = callMCP(t, session, "write_schematic", a)
		assert.True(t, isErr, text)
	}
	assert.Empty(t, engine.received())

	// engine errors are tool errors
	engine.set(func(code string) *command.LuaResponse {
		return luaResult(map[string]any{"error": "the area is not completely generated (at (0,0,0)), visit it ingame first"})
	})
	text, isErr = callMCP(t, session, "write_schematic", map[string]any{"origin": map[string]any{"x": 0, "y": 0, "z": 0}, "content": "5:return {}"})
	assert.True(t, isErr)
	assert.Contains(t, text, "not completely generated")
	engine.set(func(code string) *command.LuaResponse {
		return &command.LuaResponse{Success: false, Message: "Command crashed: boom"}
	})
	text, isErr = callMCP(t, session, "get_worldedit_pos", nil)
	assert.True(t, isErr)
	assert.Contains(t, text, "boom")

	// reads and writes are logged, dry runs aren't
	logs, err := app.Repos.LogRepository.Search(&types.LogSearch{Event: strPtr("worldedit")})
	assert.NoError(t, err)
	assert.Len(t, logs, 2)
}

func strPtr(s string) *string {
	return &s
}
