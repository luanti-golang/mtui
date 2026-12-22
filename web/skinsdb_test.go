package web_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"mtui/app"
	"mtui/bridge"
	"mtui/types"
	"mtui/types/command"
	"mtui/web"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"testing"

	"github.com/gorilla/mux"
	"github.com/luanti-golang/mtdb/mod_storage"
	"github.com/stretchr/testify/assert"
)

func createPNG(t *testing.T, width, height int) []byte {
	buf := &bytes.Buffer{}
	assert.NoError(t, png.Encode(buf, image.NewNRGBA(image.Rect(0, 0, width, height))))
	return buf.Bytes()
}

func createSkinTestApi(t *testing.T) (*web.Api, *app.App, string) {
	api, a := CreateTestApi(t)
	dir := path.Join(a.WorldDir, "worldmods", "skinsdb", "textures")
	assert.NoError(t, os.MkdirAll(dir, 0755))
	return api, a, dir
}

func callSkin(fn web.SecureHandlerFunc, username, id string, body io.Reader) *httptest.ResponseRecorder {
	r := mux.SetURLVars(httptest.NewRequest("POST", "/", body), map[string]string{"id": id})
	w := httptest.NewRecorder()
	fn(w, r, &types.Claims{Username: username})
	return w
}

func getAvatar(api *web.Api, username string) *httptest.ResponseRecorder {
	r := mux.SetURLVars(httptest.NewRequest("GET", "/", nil), map[string]string{"playername": username})
	w := httptest.NewRecorder()
	api.GetPlayerSkin(w, r)
	return w
}

func countSkinLogs(t *testing.T, a *app.App) int {
	event := "skin"
	logs, err := a.Repos.LogRepository.Search(&types.LogSearch{Event: &event})
	assert.NoError(t, err)
	return len(logs)
}

func TestSkinUpload(t *testing.T) {
	api, a, dir := createSkinTestApi(t)

	for id, height := range map[string]int{"1": 32, "6": 64} {
		data := createPNG(t, 64, height)
		w := callSkin(api.SetSkin, "foo_bar", id, bytes.NewReader(data))
		assert.Equal(t, http.StatusOK, w.Code, w.Body.String())

		// "." separator: the skin has to belong to "foo_bar", not to "foo"
		b, err := os.ReadFile(path.Join(dir, "player.foo_bar."+id+".png"))
		assert.NoError(t, err)
		assert.Equal(t, data, b)

		// ingame update
		bw := httptest.NewRecorder()
		a.Bridge.HandleGet(bw, httptest.NewRequest("GET", "/", nil))
		cmds := []*bridge.CommandRequest{}
		assert.NoError(t, json.NewDecoder(bw.Body).Decode(&cmds))
		if assert.Len(t, cmds, 1) {
			assert.Equal(t, command.COMMAND_SKINS_SET_PNG, cmds[0].Type)
			req := &command.SkinsSetPNGRequest{}
			assert.NoError(t, json.Unmarshal(cmds[0].Data, req))
			assert.Equal(t, "foo_bar", req.Playername)
			assert.Equal(t, "player.foo_bar."+id, req.SkinName)
			assert.Equal(t, base64.StdEncoding.EncodeToString(data), req.PNG)
		}

		w = callSkin(api.GetSkin, "foo_bar", id, nil)
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, "image/png", w.Result().Header.Get("Content-Type"))
		assert.Equal(t, data, w.Body.Bytes())
	}
	assert.Equal(t, 2, countSkinLogs(t, a))
}

func TestSkinUploadInvalid(t *testing.T) {
	api, a, dir := createSkinTestApi(t)
	skin := createPNG(t, 64, 64)

	for name, tc := range map[string]struct {
		id   string
		data []byte
		code int
	}{
		"slot zero":       {"0", skin, http.StatusBadRequest},
		"slot negative":   {"-5", skin, http.StatusBadRequest},
		"slot too high":   {"7", skin, http.StatusBadRequest},
		"slot not number": {"abc", skin, http.StatusBadRequest},
		"empty":           {"1", nil, http.StatusBadRequest},
		"html":            {"1", []byte("<html></html>"), http.StatusBadRequest},
		"truncated png":   {"1", skin[:len(skin)-20], http.StatusBadRequest},
		"dimensions":      {"1", createPNG(t, 32, 32), http.StatusBadRequest},
		"too large":       {"1", append(bytes.Clone(skin), make([]byte, 1024*20)...), http.StatusRequestEntityTooLarge},
	} {
		t.Run(name, func(t *testing.T) {
			// the wrapped reader hides the size: no content-length available
			w := callSkin(api.SetSkin, "foo", tc.id, io.MultiReader(bytes.NewReader(tc.data)))
			assert.Equal(t, tc.code, w.Code, w.Body.String())
		})
	}

	entries, err := os.ReadDir(dir)
	assert.NoError(t, err)
	assert.Empty(t, entries)
	assert.Equal(t, 0, countSkinLogs(t, a))
}

func TestSkinLegacyFile(t *testing.T) {
	api, a, dir := createSkinTestApi(t)
	legacy_file := path.Join(dir, "player_foo_bar_1.png")
	old_skin := createPNG(t, 64, 32)
	new_skin := createPNG(t, 64, 64)
	assert.NoError(t, os.WriteFile(legacy_file, old_skin, 0644))

	// skin selected ingame with the legacy name
	assert.NoError(t, a.DBContext.ModStorage.Create(&mod_storage.ModStorageEntry{
		ModName: "skinsdb",
		Key:     []byte("foo_bar"),
		Value:   []byte("player_foo_bar_1"),
	}))

	assert.Equal(t, old_skin, callSkin(api.GetSkin, "foo_bar", "1", nil).Body.Bytes())
	assert.Equal(t, old_skin, getAvatar(api, "foo_bar").Body.Bytes())

	// upload replaces the legacy file
	w := callSkin(api.SetSkin, "foo_bar", "1", bytes.NewReader(new_skin))
	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.NoFileExists(t, legacy_file)
	assert.Equal(t, new_skin, callSkin(api.GetSkin, "foo_bar", "1", nil).Body.Bytes())
	assert.Equal(t, new_skin, getAvatar(api, "foo_bar").Body.Bytes())
}

func TestSkinRemove(t *testing.T) {
	api, a, dir := createSkinTestApi(t)
	skin := createPNG(t, 64, 64)
	assert.NoError(t, os.WriteFile(path.Join(dir, "player.foo.1.png"), skin, 0644))
	assert.NoError(t, os.WriteFile(path.Join(dir, "player_foo_1.png"), skin, 0644))

	assert.Equal(t, http.StatusBadRequest, callSkin(api.RemoveSkin, "foo", "abc", nil).Code)
	assert.Equal(t, http.StatusOK, callSkin(api.RemoveSkin, "foo", "1", nil).Code)
	assert.Equal(t, http.StatusNotFound, callSkin(api.GetSkin, "foo", "1", nil).Code)
	assert.Equal(t, 1, countSkinLogs(t, a))

	// nothing there anymore, should not be logged as removed
	assert.Equal(t, http.StatusNotFound, callSkin(api.RemoveSkin, "foo", "1", nil).Code)
	assert.Equal(t, 1, countSkinLogs(t, a))
}
