package web

import (
	"errors"
	"fmt"
	"math/rand"
	"mtui/types"
	"net/http"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/gorilla/mux"
)

// https://stackoverflow.com/questions/22892120/how-to-generate-a-random-string-of-a-fixed-length-in-go/22892986#22892986
var letters = []rune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ")

func RandSeq(n int) string {
	b := make([]rune, n)
	for i := range b {
		b[i] = letters[rand.Intn(len(letters))]
	}
	return string(b)
}

// purpose claim of an admin-login token
const LoginAdminPurpose = "loginadmin"

// longest lifetime (exp - iat) an admin-login token may have
const LoginAdminTokenMaxLifetime = 5 * time.Minute

// ids of the admin-login tokens already used, with their expiry
var (
	used_login_tokens       = map[string]time.Time{}
	used_login_tokens_mutex sync.Mutex
)

// markLoginTokenUsed records a token id and reports false if it was used before
func markLoginTokenUsed(jti string, expires time.Time) bool {
	used_login_tokens_mutex.Lock()
	defer used_login_tokens_mutex.Unlock()

	now := time.Now()
	for id, exp := range used_login_tokens {
		if exp.Before(now) {
			delete(used_login_tokens, id)
		}
	}

	if _, used := used_login_tokens[jti]; used {
		return false
	}
	used_login_tokens[jti] = expires
	return true
}

// verifyLoginAdminToken checks a single-use admin-login token for the username:
// a HS256 jwt signed with the jwt key, with the claims
// {sub: username, purpose: "loginadmin", iat, exp, jti} and at most
// LoginAdminTokenMaxLifetime between iat and exp.
func (a *Api) verifyLoginAdminToken(token_string, username string) error {
	claims := &types.Claims{}
	_, err := jwt.ParseWithClaims(token_string, claims, func(token *jwt.Token) (any, error) {
		return []byte(a.app.Config.JWTKey), nil
	},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		jwt.WithLeeway(time.Minute), // the issuer's clock may differ from ours
		jwt.WithSubject(username),
	)
	if err != nil {
		return err
	}
	if claims.Purpose != LoginAdminPurpose {
		return errors.New("not an admin-login token")
	}
	if claims.IssuedAt == nil || claims.ID == "" {
		return errors.New("iat and jti required")
	}
	if claims.ExpiresAt.Sub(claims.IssuedAt.Time) > LoginAdminTokenMaxLifetime {
		return errors.New("token lifetime too long")
	}
	if !markLoginTokenUsed(claims.ID, claims.ExpiresAt.Time) {
		return errors.New("token already used")
	}
	return nil
}

// logs the specified user in as admin, creating the user if needed
// to be used in a provisioned environment for easy admin-onboarding.
// authorized by either:
// - "token": a short-lived, single-use jwt signed with the jwt key (see verifyLoginAdminToken)
// - "key": the jwt key itself
func (a *Api) AdminLogin(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	disable_redirect := q.Get("disable_redirect") == "true"
	username := mux.Vars(r)["username"]

	switch {
	case q.Get("token") != "":
		err := a.verifyLoginAdminToken(q.Get("token"), username)
		if err != nil {
			SendError(w, 401, fmt.Errorf("invalid token: %v", err))
			return
		}
	case q.Get("key") != "" && q.Get("key") == a.app.Config.JWTKey:
	default:
		SendError(w, 401, fmt.Errorf("invalid key"))
		return
	}

	// new admin with random password (an existing user keeps theirs)
	auth_entry, err := a.app.CreateAdmin(username, RandSeq(12))
	if err != nil {
		SendError(w, 500, err)
		return
	}

	// create log entry
	a.app.CreateUILogEntry(&types.Log{
		Username: username,
		Event:    "signup",
		Message:  fmt.Sprintf("User '%s' logged in successfully as admin", username),
	}, r)

	claims, err := a.updateToken(w, *auth_entry.ID, username)
	if err != nil {
		SendError(w, 500, err)
		return
	}

	token, err := a.createToken(claims)
	if err != nil {
		SendError(w, 500, err)
		return
	}

	if disable_redirect {
		// return jwt
		w.Write([]byte(token))
	} else {
		// redirect to main page
		http.Redirect(w, r, fmt.Sprintf("%s#/help", a.app.Config.CookiePath), http.StatusSeeOther)
	}
}
