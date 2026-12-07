package app

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"mtui/types"

	dbauth "github.com/luanti-golang/mtdb/auth"
	"github.com/sirupsen/logrus"
)

// ProvisionAdmin makes sure the user exists and has the admin privileges.
// The password is only set when the user is created: an empty one creates the
// user with a random password (log in with an admin-login link). An existing
// user keeps their password.
func (a *App) ProvisionAdmin(username, password string) error {
	existing, err := a.DBContext.Auth.Search(&dbauth.AuthSearch{UsernameIgnoreCase: &username})
	if err != nil {
		return fmt.Errorf("could not fetch auth entry: %v", err)
	}

	if password == "" {
		password, err = randomPassword(24)
		if err != nil {
			return err
		}
	}

	// CreateAdmin keeps the password of an existing user and only adds privileges
	if _, err = a.CreateAdmin(username, password); err != nil {
		return err
	}

	if len(existing) == 0 {
		logrus.WithField("username", username).Info("Provisioned admin user")
		a.CreateUILogEntry(&types.Log{
			Username: username,
			Event:    "signup",
			Message:  fmt.Sprintf("Admin user '%s' provisioned", username),
		}, nil)
	}
	return nil
}

func randomPassword(n int) (string, error) {
	b := make([]rune, n)
	max := big.NewInt(int64(len(letters)))
	for i := range b {
		idx, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", fmt.Errorf("could not generate password: %v", err)
		}
		b[i] = letters[idx.Int64()]
	}
	return string(b), nil
}
