package auth

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

func TestNewCredentials(t *testing.T) {
	tests := []struct {
		user, domain, want string
	}{
		{"alice", "contoso.local", `contoso.local\alice`},
		{`CONTOSO\alice`, "", `CONTOSO\alice`},
		{"alice@contoso.local", "", "alice@contoso.local"},
		{"alice", "", ""},
		{`CONTOSO\alice`, "contoso.local", ""},
		{"", "contoso.local", ""},
	}
	for _, tt := range tests {
		got, err := NewCredentials(tt.user, tt.domain, "secret")
		if (err != nil) != (tt.want == "") {
			t.Errorf("NewCredentials(%q, %q): unexpected error %v", tt.user, tt.domain, err)
		}
		if got.Username != tt.want {
			t.Errorf("NewCredentials(%q, %q) = %q, want %q", tt.user, tt.domain, got.Username, tt.want)
		}
	}
}

func TestDNSDomain(t *testing.T) {
	for user, want := range map[string]string{
		`contoso.local\alice`: "contoso.local", "alice@contoso.local": "contoso.local", `CONTOSO\alice`: "", "alice": "",
	} {
		if got := (Credentials{Username: user}).DNSDomain(); got != want {
			t.Errorf("%s: got %q, want %q", user, got, want)
		}
	}
}

func TestSecretIsNeverPrinted(t *testing.T) {
	c := Credentials{Username: `CONTOSO\alice`, Password: "hunter2"}
	var out bytes.Buffer
	for _, format := range []string{"%v", "%+v", "%#v", "%s"} {
		fmt.Fprintf(&out, format, c)
	}
	fmt.Fprintf(&out, "%q %x", c.Password, c.Password)
	slog.New(slog.NewJSONHandler(&out, nil)).Info("login", "credentials", c, "password", c.Password)
	if err := json.NewEncoder(&out).Encode(c); err != nil {
		t.Fatal(err)
	}
	if s := out.String(); strings.Contains(s, "hunter2") || strings.Contains(s, "68756e74657232") {
		t.Errorf("password leaked: %s", s)
	}
}
