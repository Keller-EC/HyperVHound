package hyperv

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/Keller-EC/HyperVHound/internal/wmi"
)

func item(name, data string) string {
	return `<INSTANCE CLASSNAME="Msvm_KvpExchangeDataItem"><PROPERTY NAME="Data" TYPE="string"><VALUE>` + data +
		`</VALUE></PROPERTY><PROPERTY NAME="Name" TYPE="string"><VALUE>` + name + `</VALUE></PROPERTY></INSTANCE>`
}

func TestParseGuestCleansNames(t *testing.T) {
	tests := []struct{ name, data, want string }{
		{"plain", "dc01.contoso.local", "dc01.contoso.local"},
		{"trailing dot", "dc01.contoso.local.", "dc01.contoso.local"},
		{"escape sequence", "dc01&#x9;\x7f.contoso.local", "dc01.contoso.local"},
		{"right-to-left override", "dc01\u202e.contoso.local", "dc01.contoso.local"},
		{"too long", strings.Repeat("a", wmi.MaxText+1), ""},
	}
	for _, tt := range tests {
		guest, err := parseGuest([]string{item("OSName", "Windows"), item("FullyQualifiedDomainName", tt.data)})
		if err != nil {
			t.Errorf("%s: %v", tt.name, err)
			continue
		}
		if guest.FQDN != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, guest.FQDN, tt.want)
		}
	}
}

func TestParseGuestKeepsGoodItems(t *testing.T) {
	guest, err := parseGuest([]string{"<INSTANCE>", item("FullyQualifiedDomainName", "dc01.contoso.local")})
	if err == nil {
		t.Error("the broken item was not reported")
	}
	if guest == nil || guest.FQDN != "dc01.contoso.local" {
		t.Errorf("got %+v", guest)
	}
}

func TestParseGuestWithoutData(t *testing.T) {
	for _, items := range [][]string{nil, {}, {item("ProductType", "2")}, {item("FullyQualifiedDomainName", "")}} {
		if guest, err := parseGuest(items); guest != nil || err != nil {
			t.Errorf("%q: got %+v, %v", items, guest, err)
		}
	}
}

func FuzzParseGuest(f *testing.F) {
	f.Add(item("FullyQualifiedDomainName", "dc01.contoso.local"))
	f.Add("<INSTANCE>")
	f.Add("")
	f.Fuzz(func(t *testing.T, raw string) {
		guest, _ := parseGuest([]string{raw})
		if guest == nil {
			return
		}
		for _, s := range []string{guest.FQDN, guest.OSName, guest.OSVersion} {
			if utf8.RuneCountInString(s) > wmi.MaxText {
				t.Errorf("too long: %d", len(s))
			}
			for _, r := range s {
				if !unicode.IsPrint(r) {
					t.Errorf("unprintable %U in %q", r, s)
				}
			}
		}
	})
}
