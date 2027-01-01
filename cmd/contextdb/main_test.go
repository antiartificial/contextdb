package main

import (
	"testing"

	"github.com/matryer/is"
)

func TestParseUUIDList(t *testing.T) {
	is := is.New(t)

	ids, err := parseUUIDList("550e8400-e29b-41d4-a716-446655440000,550e8400-e29b-41d4-a716-446655440001")

	is.NoErr(err)
	is.Equal(len(ids), 2)
	is.Equal(ids[0].String(), "550e8400-e29b-41d4-a716-446655440000")
	is.Equal(ids[1].String(), "550e8400-e29b-41d4-a716-446655440001")
}

func TestParseUUIDListRejectsInvalidSeed(t *testing.T) {
	is := is.New(t)

	_, err := parseUUIDList("not-a-uuid")

	is.True(err != nil)
}

func TestNewLoggerFormats(t *testing.T) {
	for _, tc := range []struct {
		format  string
		wantErr bool
	}{
		{"", false},
		{"text", false},
		{"json", false},
		{"JSON", false},
		{"xml", true},
	} {
		l, err := newLogger(tc.format, "info")
		if tc.wantErr {
			if err == nil {
				t.Errorf("newLogger(%q) expected error", tc.format)
			}
			continue
		}
		if err != nil || l == nil {
			t.Errorf("newLogger(%q) unexpected err=%v logger=%v", tc.format, err, l)
		}
	}
}
