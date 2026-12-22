package web_test

import (
	"mtui/types"
	"mtui/types/command"
	"net/http/httptest"
	"testing"

	authdb "github.com/luanti-golang/mtdb/auth"
	"github.com/stretchr/testify/assert"
)

func TestMCPGetPointedNode(t *testing.T) {
	api, app := CreateTestApi(t)
	assert.NoError(t, app.Repos.FeatureRepository.Set(&types.Feature{Name: types.FEATURE_API, Enabled: true}))
	assert.NoError(t, app.Repos.FeatureRepository.Set(&types.Feature{Name: types.FEATURE_MCP, Enabled: true}))

	engine := &fakeEngine{}
	engine.set(func(code string) *command.LuaResponse { return luaResult(nil) })
	engine.run(app.Bridge)

	srv := httptest.NewServer(api.MCPHandler())
	defer srv.Close()

	// "interact" priv only
	session := connectMCP(t, srv.URL, loginToken(t, api))
	defer session.Close()

	// hit: own player by default
	engine.set(func(code string) *command.LuaResponse {
		return luaResult(map[string]any{
			"pos":         map[string]any{"x": 1, "y": 2.0, "z": -3},
			"above":       map[string]any{"x": 1, "y": 3, "z": -3},
			"node":        map[string]any{"name": "default:stone", "param1": 0, "param2": 0},
			"description": "Stone",
			"distance":    2.5,
			"range":       4,
			"item":        "",
		})
	})
	text, isErr := callMCP(t, session, "get_pointed_node", nil)
	assert.False(t, isErr, text)
	assert.JSONEq(t, `{"player":"singleplayer","pos":{"x":1,"y":2,"z":-3},"above":{"x":1,"y":3,"z":-3},
		"node":{"name":"default:stone","param1":0,"param2":0},"description":"Stone","distance":2.5,"range":4,"item":""}`, text)
	codes := engine.received()
	if assert.Len(t, codes, 1) {
		assert.Contains(t, codes[0], `local name = "singleplayer"`)
	}

	// miss: pos is null
	engine.set(func(code string) *command.LuaResponse {
		return luaResult(map[string]any{"range": 10, "item": "default:pick_steel"})
	})
	text, isErr = callMCP(t, session, "get_pointed_node", map[string]any{"name": "singleplayer"})
	assert.False(t, isErr, text)
	assert.JSONEq(t, `{"player":"singleplayer","pos":null,"range":10,"item":"default:pick_steel"}`, text)

	// other players need the ban priv, nothing reaches the engine
	engine.set(func(code string) *command.LuaResponse { return luaResult(nil) })
	text, isErr = callMCP(t, session, "get_pointed_node", map[string]any{"name": "bob"})
	assert.True(t, isErr)
	assert.Contains(t, text, "'ban' priv")
	assert.Empty(t, engine.received())

	// with the ban priv: allowed, the name is quoted
	auth_entry, err := app.DBContext.Auth.GetByUsername("singleplayer")
	assert.NoError(t, err)
	assert.NoError(t, app.DBContext.Privs.Create(&authdb.PrivilegeEntry{ID: *auth_entry.ID, Privilege: types.PRIV_BAN}))
	session2 := connectMCP(t, srv.URL, loginToken(t, api))
	defer session2.Close()

	engine.set(func(code string) *command.LuaResponse {
		return luaResult(map[string]any{"error": `player 'bo"b' is not online`})
	})
	text, isErr = callMCP(t, session2, "get_pointed_node", map[string]any{"name": `bo"b`})
	assert.True(t, isErr)
	assert.Contains(t, text, "is not online")
	codes = engine.received()
	if assert.Len(t, codes, 1) {
		assert.Contains(t, codes[0], `local name = "bo\"b"`)
	}
}
