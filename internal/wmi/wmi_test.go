package wmi

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/oiweiwei/go-msrpc/msrpc/erref/hresult"
	"github.com/oiweiwei/go-msrpc/msrpc/erref/win32"
	wmierr "github.com/oiweiwei/go-msrpc/msrpc/erref/wmi"
)

func TestObjectTellsNullFromFalse(t *testing.T) {
	o := Object{"No": false, "Null": nil, "Name": "HV01", "State": uint16(2), "Items": []string{"a"}}

	if v, ok := o.Bool("No"); v || !ok {
		t.Errorf("Bool(No) = %v, %v", v, ok)
	}
	for _, name := range []string{"Null", "Missing", "Name"} {
		if _, ok := o.Bool(name); ok {
			t.Errorf("Bool(%s) must be unknown", name)
		}
		if _, ok := o.Int(name); ok {
			t.Errorf("Int(%s) must be unknown", name)
		}
	}
	if v, ok := o.Int("State"); v != 2 || !ok {
		t.Errorf("Int(State) = %v, %v", v, ok)
	}
	if v, ok := o.String("Name"); v != "HV01" || !ok {
		t.Errorf("String(Name) = %v, %v", v, ok)
	}
	if v, ok := o.Strings("Items"); len(v) != 1 || !ok {
		t.Errorf("Strings(Items) = %v, %v", v, ok)
	}
}

func TestClassify(t *testing.T) {
	denied := fmt.Errorf("call: %w", win32.ErrorAccessDenied)
	tests := []struct {
		name string
		err  error
		want error
	}{
		{"win32 denied", classify(denied), ErrAccessDenied},
		{"com denied", classify(&hresult.Error{Code: codeCOMAccessDenied}), ErrAccessDenied},
		{"wmi denied", classify(&wmierr.Error{Code: codeWMIAccessDenied}), ErrAccessDenied},
		{"namespace", classify(&wmierr.Error{Code: codeInvalidNamespace}), ErrNamespaceNotFound},
		{"class", classify(&wmierr.Error{Code: codeInvalidClass}), ErrClassNotFound},
		{"denied during login", classifyLogin(denied), ErrLoginFailed},
		{"bad password", classifyLogin(win32.ErrorLogonFailure), ErrLoginFailed},
	}
	for _, tt := range tests {
		if !errors.Is(tt.err, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, tt.err, tt.want)
		}
	}
	other := errors.New("broken pipe")
	if classify(other).Error() != other.Error() || classifyLogin(other).Error() != other.Error() {
		t.Error("unknown errors must stay unchanged")
	}
}

func TestQueryRejectsEverythingButSelect(t *testing.T) {
	for _, wql := range []string{"", "DELETE FROM Msvm_ComputerSystem", "select * from x", "ASSOCIATORS OF {x}"} {
		// A nil connection proves that nothing is sent.
		if _, err := (&Client{}).Query(context.Background(), "root", wql); err == nil {
			t.Errorf("%q was accepted", wql)
		}
	}
}

func TestProbeReportsUnreachableHost(t *testing.T) {
	// 192.0.2.0/24 is reserved for documentation and never routed.
	start := time.Now()
	err := Probe(context.Background(), "192.0.2.1", 200*time.Millisecond)
	if !errors.Is(err, ErrUnreachable) {
		t.Fatalf("got %v, want ErrUnreachable", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestCleanNote(t *testing.T) {
	long := strings.Repeat("я", MaxNote+1)
	for in, want := range map[string]string{
		"":                               "",
		" \r\n ":                         "",
		"first\r\nsecond\rthird\tend":    "first\nsecond\nthird end",
		"red\x1b[31m\u202etext\x00\xff!": "red[31mtext!",
		long[:len(long)-2]:               long[:len(long)-2],
		long:                             long[:len(long)-2] + " [cut]",
	} {
		if got := CleanNote(in); got != want {
			t.Errorf("%.40q: got %.60q, want %.60q", in, got, want)
		}
	}
}
