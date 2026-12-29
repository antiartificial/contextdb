package server_test

import (
	"testing"

	"github.com/matryer/is"

	"github.com/antiartificial/contextdb/internal/server"
)

func TestParseToken_Valid(t *testing.T) {
	is := is.New(t)

	tok, err := server.ParseToken("acme:read,write:s3cret")
	is.NoErr(err)
	is.Equal(tok.Tenant, "acme")
	is.Equal(len(tok.Permissions), 2)
	is.Equal(tok.Permissions[0], server.PermRead)
	is.Equal(tok.Permissions[1], server.PermWrite)
	is.Equal(tok.Raw, "acme:read,write:s3cret")
}

func TestParseToken_AdminOnly(t *testing.T) {
	is := is.New(t)

	tok, err := server.ParseToken("tenant1:admin:key123")
	is.NoErr(err)
	is.Equal(tok.Tenant, "tenant1")
	is.Equal(len(tok.Permissions), 1)
	is.Equal(tok.Permissions[0], server.PermAdmin)
}

func TestParseToken_EmptyPermsDefaultsToRead(t *testing.T) {
	is := is.New(t)

	tok, err := server.ParseToken("tenant1::secretkey")
	is.NoErr(err)
	is.Equal(len(tok.Permissions), 1)
	is.Equal(tok.Permissions[0], server.PermRead)
}

func TestParseToken_EmptyString(t *testing.T) {
	_, err := server.ParseToken("")
	if err == nil {
		t.Error("expected error for empty token")
	}
}

func TestParseToken_MissingParts(t *testing.T) {
	_, err := server.ParseToken("justonepart")
	if err == nil {
		t.Error("expected error for single-part token")
	}
}

func TestParseToken_TwoParts(t *testing.T) {
	_, err := server.ParseToken("tenant:secret")
	if err == nil {
		t.Error("expected error for two-part token")
	}
}

func TestParseToken_EmptyTenant(t *testing.T) {
	_, err := server.ParseToken(":read:secret")
	if err == nil {
		t.Error("expected error for empty tenant")
	}
}

func TestParseToken_EmptySecret(t *testing.T) {
	_, err := server.ParseToken("tenant:read:")
	if err == nil {
		t.Error("expected error for empty secret")
	}
}

func TestParseToken_UnknownPermission(t *testing.T) {
	_, err := server.ParseToken("tenant:delete:secret")
	if err == nil {
		t.Error("expected error for unknown permission")
	}
}

func TestParseToken_AllPermissions(t *testing.T) {
	is := is.New(t)

	tok, err := server.ParseToken("acme:read,write,admin:key")
	is.NoErr(err)
	is.Equal(len(tok.Permissions), 3)
}

func TestToken_HasPermission(t *testing.T) {
	is := is.New(t)

	readOnly := server.Token{Permissions: []server.Permission{server.PermRead}}
	is.True(readOnly.HasPermission(server.PermRead))
	is.True(!readOnly.HasPermission(server.PermWrite))
	is.True(!readOnly.HasPermission(server.PermAdmin))

	admin := server.Token{Permissions: []server.Permission{server.PermAdmin}}
	is.True(admin.HasPermission(server.PermRead))
	is.True(admin.HasPermission(server.PermWrite))
	is.True(admin.HasPermission(server.PermAdmin))
}
