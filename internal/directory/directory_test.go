package directory

import (
	"context"
	"encoding/hex"
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/go-ldap/ldap/v3"
)

func TestFormatSID(t *testing.T) {
	tests := map[string]string{
		"0102000000000005200000004202" + "0000":                         "S-1-5-32-578",
		"010500000000000515000000c7353a428e6b748455a1aec65104" + "0000": "S-1-5-21-1111111111-2222222222-3333333333-1105",
		"01010000000000010000" + "0000":                                 "S-1-1-0",
		"":                                                              "",
		"0105000000000005150000":                                        "",
		"0202000000000005200000004202" + "0000":                         "",
	}
	for in, want := range tests {
		raw, err := hex.DecodeString(in)
		if err != nil {
			t.Fatal(err)
		}
		got, err := formatSID(raw)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("%s: got %q, %v, want %q", in, got, err, want)
		}
	}
}

func TestParseARecord(t *testing.T) {
	header := func(length, kind byte) []byte {
		b := make([]byte, 24)
		b[0], b[2] = length, kind
		return b
	}
	if got := parseARecord(append(header(4, 1), 192, 0, 2, 10)); !got.Equal(net.IPv4(192, 0, 2, 10)) {
		t.Errorf("got %v", got)
	}
	for name, record := range map[string][]byte{
		"empty": nil, "short": header(4, 1), "other type": append(header(4, 28), 192, 0, 2, 10), "wrong length": append(header(16, 1), 192, 0, 2, 10),
	} {
		if got := parseARecord(record); got != nil {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestClassifyLogin(t *testing.T) {
	ldapError := func(code uint16, text string) error { return ldap.NewError(code, errors.New(text)) }
	if classifyLogin(nil) != nil {
		t.Error("success became an error")
	}
	wrong := classifyLogin(ldapError(ldap.LDAPResultInvalidCredentials, "AcceptSecurityContext error, data 52e"))
	if !errors.Is(wrong, ErrLoginFailed) {
		t.Errorf("wrong password: %v", wrong)
	}
	locked := classifyLogin(ldapError(ldap.LDAPResultInvalidCredentials, "AcceptSecurityContext error, data 775, v4f7c\x00"))
	if !errors.Is(locked, ErrLoginFailed) || !strings.Contains(locked.Error(), "the account is locked") {
		t.Errorf("locked account: %v", locked)
	}
	// The next scheme may still work, so this must not look like a wrong password.
	binding := classifyLogin(ldapError(ldap.LDAPResultInvalidCredentials, "AcceptSecurityContext error, data 80090346"))
	if errors.Is(binding, ErrLoginFailed) {
		t.Errorf("channel binding: %v", binding)
	}
	signing := classifyLogin(ldapError(ldap.LDAPResultStrongAuthRequired, "00002028"))
	if !errors.Is(signing, ErrSigningRequired) {
		t.Errorf("signing: %v", signing)
	}
	if text := plain(errors.New("data 52e, v4f7c\x00")).Error(); text != "data 52e, v4f7c" {
		t.Errorf("got %q", text)
	}
}

func TestEqualsEscapesInput(t *testing.T) {
	if got := equals("dNSHostName", "*)(cn=\x00"); got != `(dNSHostName=\2a\29\28cn=\00)` {
		t.Errorf("got %s", got)
	}
}

func TestLookupHostKeepsAddresses(t *testing.T) {
	got, err := new(Client).LookupHost(context.Background(), "192.0.2.10")
	if err != nil || len(got) != 1 || got[0] != "192.0.2.10" {
		t.Errorf("got %v, %v", got, err)
	}
}
