package web_test

import (
	"context"
	"mtui/types"
	"mtui/types/command"
	"net/http/httptest"
	"testing"

	authdb "github.com/luanti-golang/mtdb/auth"
	"github.com/stretchr/testify/assert"
)

func TestMCPExecuteLua(t *testing.T) {
	api, app := CreateTestApi(t)
	assert.NoError(t, app.Repos.FeatureRepository.Set(&types.Feature{Name: types.FEATURE_API, Enabled: true}))
	assert.NoError(t, app.Repos.FeatureRepository.Set(&types.Feature{Name: types.FEATURE_MCP, Enabled: true}))

	engine := &fakeEngine{}
	engine.set(func(code string) *command.LuaResponse { return luaResult(nil) })
	engine.run(app.Bridge)

	srv := httptest.NewServer(api.MCPHandler())
	defer srv.Close()

	hasTool := func(token string) bool {
		session := connectMCP(t, srv.URL, token)
		defer session.Close()
		tools, err := session.ListTools(context.Background(), nil)
		assert.NoError(t, err)
		for _, tool := range tools.Tools {
			if tool.Name == "execute_lua" {
				return true
			}
		}
		return false
	}

	// feature enabled, but no server priv
	assert.NoError(t, app.Repos.FeatureRepository.Set(&types.Feature{Name: types.FEATURE_LUASHELL, Enabled: true}))
	assert.False(t, hasTool(loginToken(t, api)), "requires the server priv")

	// server priv, but the lua shell feature disabled
	auth_entry, err := app.DBContext.Auth.GetByUsername("singleplayer")
	assert.NoError(t, err)
	assert.NoError(t, app.DBContext.Privs.Create(&authdb.PrivilegeEntry{ID: *auth_entry.ID, Privilege: types.PRIV_SERVER}))
	assert.NoError(t, app.Repos.FeatureRepository.Set(&types.Feature{Name: types.FEATURE_LUASHELL, Enabled: false}))
	token := loginToken(t, api)
	assert.False(t, hasTool(token), "requires the luashell feature")

	assert.NoError(t, app.Repos.FeatureRepository.Set(&types.Feature{Name: types.FEATURE_LUASHELL, Enabled: true}))
	assert.True(t, hasTool(token))

	session := connectMCP(t, srv.URL, token)
	defer session.Close()

	// result is returned as json, the code is sent unchanged
	engine.set(func(code string) *command.LuaResponse {
		return luaResult(map[string]any{"count": 3})
	})
	code := `local n = 0 for _ in pairs({a=1, b="'x'", c=3}) do n = n + 1 end return {count = n}`
	text, isErr := callMCP(t, session, "execute_lua", map[string]any{"code": code})
	assert.False(t, isErr, text)
	assert.JSONEq(t, `{"count":3}`, text)
	assert.Equal(t, []string{code}, engine.received())

	// nothing returned
	engine.set(func(code string) *command.LuaResponse { return &command.LuaResponse{Success: true} })
	text, isErr = callMCP(t, session, "execute_lua", map[string]any{"code": "print('hi')"})
	assert.False(t, isErr, text)
	assert.Equal(t, "null", text)

	// lua errors are tool errors
	engine.set(func(code string) *command.LuaResponse {
		return &command.LuaResponse{Success: false, Message: `Command crashed: "boom"`}
	})
	text, isErr = callMCP(t, session, "execute_lua", map[string]any{"code": "error('boom')"})
	assert.True(t, isErr)
	assert.Contains(t, text, "boom")

	// empty code never reaches the engine
	engine.set(func(code string) *command.LuaResponse { return luaResult(nil) })
	_, isErr = callMCP(t, session, "execute_lua", map[string]any{"code": "  "})
	assert.True(t, isErr)
	assert.Empty(t, engine.received())

	// every execution is logged with the code
	logs, err := app.Repos.LogRepository.Search(&types.LogSearch{Event: strPtr("lua")})
	assert.NoError(t, err)
	assert.Len(t, logs, 3)
}
