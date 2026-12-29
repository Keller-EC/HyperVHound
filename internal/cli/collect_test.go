package cli

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/Keller-EC/HyperVHound/internal/model"
	"github.com/Keller-EC/HyperVHound/internal/runner"
)

func TestCollectRejectsBadArguments(t *testing.T) {
	tests := map[string][]string{
		"no target":             {"-u", `CONTOSO\alice`},
		"bad target":            {"-t", "HV01;HV02", "-u", `CONTOSO\alice`},
		"missing file":          {"--target-file", "missing.txt", "-u", `CONTOSO\alice`},
		"no workers":            {"-t", "HV01", "-u", `CONTOSO\alice`, "--workers", "0"},
		"no user":               {"-t", "HV01"},
		"no domain":             {"-t", "HV01", "-u", "alice"},
		"target and discover":   {"-t", "HV01", "--discover", "-u", `CONTOSO\alice`},
		"discover without ldap": {"--discover", "--no-ldap", "-u", `CONTOSO\alice`},
		"unknown scheme":        {"-t", "HV01", "-u", `CONTOSO\alice`, "--ldap-scheme", "http"},
		"zero timeout":          {"-t", "HV01", "-u", `CONTOSO\alice`, "--host-timeout", "0s"},
		"empty stdin":           {"-t", "HV01", "-u", `CONTOSO\alice`},
		"extra operand":         {"HV01"},
	}
	for name, args := range tests {
		cmd := NewRootCommand("dev")
		cmd.SetIn(strings.NewReader(""))
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		cmd.SetArgs(append([]string{"collect"}, args...))
		if err := cmd.Execute(); ExitCode(err) != 1 {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestReadPasswordFromPipe(t *testing.T) {
	for in, want := range map[string]string{"secret\n": "secret", "secret\r\n": "secret", " pass word ": " pass word "} {
		got, err := readPassword(strings.NewReader(in), io.Discard, "alice")
		if err != nil || string(got) != want {
			t.Errorf("%q: got %q, %v", in, string(got), err)
		}
	}
}

func TestPrintHost(t *testing.T) {
	no := false
	host := model.Host{
		Target: "192.0.2.10", Name: "HV01", Status: model.StatusPartial,
		Parts: []model.Part{{Name: "machines", Status: model.PartOK}, {Name: "guests", Status: model.PartFailed, Error: "connection reset"}},
		VMs: []model.VM{
			{ID: "11111111-AAAA-4AAA-8AAA-000000000001", Name: "DC01", State: "running", Shielded: &no, Guest: &model.Guest{FQDN: "DC01.contoso.local"}, Computer: &model.Computer{Name: "DC01", ByGuestName: true}},
			{ID: "11111111-AAAA-4AAA-8AAA-000000000002", Name: "FS01", State: "off", Computer: &model.Computer{Name: "FS01"}},
			{ID: "11111111-AAAA-4AAA-8AAA-000000000003", Name: "WEB01", State: "off"},
		},
		HyperVAdmins: []model.Principal{
			{SID: "S-1-5-21-1111111111-2222222222-3333333333-1201"},
			{SID: "S-1-5-21-4444444444-5555555555-6666666666-1001", Name: `HV01\backup`, Local: true},
			{Name: `CONTOSO\alice`},
		},
	}
	var out bytes.Buffer
	if err := printHost(&out, host); err != nil {
		t.Fatal(err)
	}
	want := `192.0.2.10 (HV01): partial, virtual machines: 3

NAME   STATE    SHIELDED  GUEST               AD COMPUTER  ID
DC01   running  no        DC01.contoso.local  DC01         11111111-AAAA-4AAA-8AAA-000000000001
FS01   off      unknown   unknown             maybe FS01   11111111-AAAA-4AAA-8AAA-000000000002
WEB01  off      unknown   unknown             -            11111111-AAAA-4AAA-8AAA-000000000003

HYPER-V ADMINISTRATORS
S-1-5-21-1111111111-2222222222-3333333333-1201
S-1-5-21-4444444444-5555555555-6666666666-1001 HV01\backup (local account)
CONTOSO\alice
warning: guests: failed: connection reset
`
	if out.String() != want {
		t.Errorf("got:\n%s", out.String())
	}
}

func TestExitCodeOfHost(t *testing.T) {
	for status, want := range map[model.HostStatus]int{
		model.StatusOK: 0, model.StatusPartial: 2, model.StatusNoRights: 1, model.StatusError: 1,
	} {
		if got := ExitCode(hostError(model.Host{Status: status, Error: "failed"})); got != want {
			t.Errorf("%s: got %d, want %d", status, got, want)
		}
	}
}

func TestExitCodeOfSeveralHosts(t *testing.T) {
	host := func(s model.HostStatus) runner.Result {
		return runner.Result{Host: model.Host{Status: s, Error: "failed"}}
	}
	ok, partial, dead := host(model.StatusOK), host(model.StatusPartial), host(model.StatusUnreachable)
	for name, tt := range map[string]struct {
		results []runner.Result
		want    int
	}{
		"all ok": {[]runner.Result{ok, ok}, 0}, "one incomplete": {[]runner.Result{ok, partial}, 2},
		"one dead": {[]runner.Result{ok, dead}, 2}, "all dead": {[]runner.Result{dead, dead}, 1},
	} {
		if got := ExitCode(resultsError(tt.results)); got != tt.want {
			t.Errorf("%s: got %d, want %d", name, got, tt.want)
		}
	}
}
