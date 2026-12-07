package app_test

import (
	"mtui/auth"
	"mtui/testutil"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestProvisionAdmin(t *testing.T) {
	a := testutil.NewApp(t)

	assert.NoError(t, a.ProvisionAdmin("owner", "secret1"))
	entry, err := a.DBContext.Auth.GetByUsername("owner")
	assert.NoError(t, err)
	assert.NotNil(t, entry)

	privs, err := a.DBContext.Privs.GetByID(*entry.ID)
	assert.NoError(t, err)
	names := []string{}
	for _, p := range privs {
		names = append(names, p.Privilege)
	}
	assert.Contains(t, names, "server")
	assert.Contains(t, names, "privs")

	// a second start keeps the password
	assert.NoError(t, a.ProvisionAdmin("owner", "other"))
	entry, err = a.DBContext.Auth.GetByUsername("owner")
	assert.NoError(t, err)
	salt, verifier, err := auth.ParseDBPassword(entry.Password)
	assert.NoError(t, err)
	ok, err := auth.VerifyAuth("owner", "secret1", salt, verifier)
	assert.NoError(t, err)
	assert.True(t, ok)

	// random password, and no onboarding any more
	assert.NoError(t, a.ProvisionAdmin("second", ""))
	entry, err = a.DBContext.Auth.GetByUsername("second")
	assert.NoError(t, err)
	assert.NotNil(t, entry)

	assert.Error(t, a.ProvisionAdmin("invalid name", ""))
}
