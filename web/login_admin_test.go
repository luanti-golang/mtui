package web_test

import (
	"mtui/types"
	"mtui/web"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
)

func adminLoginToken(t *testing.T, key string, claims *types.Claims) string {
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(key))
	assert.NoError(t, err)
	return s
}

func validLoginClaims(username, jti string) *types.Claims {
	now := time.Now()
	return &types.Claims{
		RegisteredClaims: &jwt.RegisteredClaims{
			Subject:   username,
			ID:        jti,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Minute)),
		},
		Purpose: web.LoginAdminPurpose,
	}
}

func adminLogin(api *web.Api, username string, q url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", "http://localhost/api/loginadmin/"+username+"?"+q.Encode(), nil)
	r = mux.SetURLVars(r, map[string]string{"username": username})
	w := httptest.NewRecorder()
	api.AdminLogin(w, r)
	return w
}

func TestAdminLoginToken(t *testing.T) {
	api, app := CreateTestApi(t)
	key := app.Config.JWTKey

	tok := adminLoginToken(t, key, validLoginClaims("owner", "jti-ok"))
	w := adminLogin(api, "owner", url.Values{"token": {tok}})
	assert.Equal(t, 303, w.Result().StatusCode)
	assert.NotEmpty(t, w.Header().Get("Set-Cookie"))

	entry, err := app.DBContext.Auth.GetByUsername("owner")
	assert.NoError(t, err)
	assert.NotNil(t, entry)

	// single use
	w = adminLogin(api, "owner", url.Values{"token": {tok}})
	assert.Equal(t, 401, w.Result().StatusCode)
}

func TestAdminLoginTokenRejected(t *testing.T) {
	api, app := CreateTestApi(t)
	key := app.Config.JWTKey
	now := time.Now()

	cases := map[string]func() string{
		"wrong key":  func() string { return adminLoginToken(t, "other-key", validLoginClaims("owner", "a")) },
		"other user": func() string { return adminLoginToken(t, key, validLoginClaims("someone", "b")) },
		"no purpose": func() string {
			c := validLoginClaims("owner", "c")
			c.Purpose = ""
			return adminLoginToken(t, key, c)
		},
		"expired": func() string {
			c := validLoginClaims("owner", "d")
			c.IssuedAt = jwt.NewNumericDate(now.Add(-10 * time.Minute))
			c.ExpiresAt = jwt.NewNumericDate(now.Add(-9 * time.Minute))
			return adminLoginToken(t, key, c)
		},
		"too long": func() string {
			c := validLoginClaims("owner", "e")
			c.ExpiresAt = jwt.NewNumericDate(now.Add(time.Hour))
			return adminLoginToken(t, key, c)
		},
		"no jti": func() string { return adminLoginToken(t, key, validLoginClaims("owner", "")) },
		"no iat": func() string {
			c := validLoginClaims("owner", "f")
			c.IssuedAt = nil
			return adminLoginToken(t, key, c)
		},
		"session token": func() string {
			return adminLoginToken(t, key, &types.Claims{
				RegisteredClaims: &jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(now.Add(time.Minute))},
				Username:         "owner",
				Privileges:       []string{"server"},
			})
		},
	}
	for name, tok := range cases {
		t.Run(name, func(t *testing.T) {
			w := adminLogin(api, "owner", url.Values{"token": {tok()}})
			assert.Equal(t, 401, w.Result().StatusCode)
		})
	}

	entry, err := app.DBContext.Auth.GetByUsername("owner")
	assert.NoError(t, err)
	assert.Nil(t, entry)
}

func TestAdminLoginKey(t *testing.T) {
	api, app := CreateTestApi(t)

	w := adminLogin(api, "owner", url.Values{"key": {"wrong"}})
	assert.Equal(t, 401, w.Result().StatusCode)
	w = adminLogin(api, "owner", url.Values{})
	assert.Equal(t, 401, w.Result().StatusCode)

	w = adminLogin(api, "owner", url.Values{"key": {app.Config.JWTKey}})
	assert.Equal(t, 303, w.Result().StatusCode)
}

func TestLoginTokenIsNoSession(t *testing.T) {
	api, app := CreateTestApi(t)
	tok := adminLoginToken(t, app.Config.JWTKey, validLoginClaims("singleplayer", "s"))

	r := httptest.NewRequest("GET", "http://", nil)
	r.Header.Add("Cookie", web.TOKEN_COOKIE_NAME+"="+tok)
	w := httptest.NewRecorder()
	api.GetLogin(w, r)
	assert.NotEqual(t, 200, w.Result().StatusCode)
}
