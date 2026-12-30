package resolve

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Keller-EC/HyperVHound/internal/directory"
	"github.com/Keller-EC/HyperVHound/internal/model"
)

const sid = "S-1-5-21-1111111111-2222222222-3333333333-"

type fakeDirectory struct {
	computers []directory.Computer
	accounts  map[string]string
	err       error
}

func (fakeDirectory) Domain() string  { return "contoso.local" }
func (fakeDirectory) NetBIOS() string { return "CONTOSO" }

func (f fakeDirectory) Computers(dnsNames, accountNames []string) ([]directory.Computer, error) {
	var found []directory.Computer
	for _, c := range f.computers {
		if slices.Contains(dnsNames, strings.ToLower(c.DNSName)) || slices.Contains(accountNames, strings.ToLower(c.Name)) {
			found = append(found, c)
		}
	}
	return found, f.err
}

func (f fakeDirectory) HaveGuestRecord(computers []directory.Computer) (map[string]bool, error) {
	found := map[string]bool{}
	for _, c := range computers {
		found[c.DN] = c.Name == "DC01"
	}
	return found, nil
}

func (f fakeDirectory) AccountSIDs(names []string) (map[string]string, error) {
	found := map[string]string{}
	for _, n := range names {
		if s, ok := f.accounts[strings.ToLower(n)]; ok {
			found[strings.ToLower(n)] = s
		}
	}
	return found, nil
}

func computer(name, rid string) directory.Computer {
	return directory.Computer{DN: "CN=" + name, SID: sid + rid, Name: name, DNSName: name + ".contoso.local"}
}

func contoso() fakeDirectory {
	return fakeDirectory{
		computers: []directory.Computer{computer("DC01", "1000"), computer("HV01", "1105"), computer("FS01", "1110")},
		accounts:  map[string]string{"hyperv-operators": sid + "1201"},
	}
}

func hv01(vms ...model.VM) *model.Host {
	return &model.Host{Target: "192.0.2.10", Name: "HV01", FQDN: "hv01.contoso.local", Domain: "contoso.local", Status: model.StatusOK, VMs: vms}
}

func guest(name string) *model.Guest { return &model.Guest{FQDN: name} }

func TestGuests(t *testing.T) {
	tests := []struct {
		name string
		vm   model.VM
		want *model.Computer
	}{
		{"name from the guest", model.VM{Name: "old label", Guest: guest("DC01.Contoso.local")}, &model.Computer{SID: sid + "1000", Name: "DC01", ByGuestName: true, GuestRecord: true}},
		{"machine is off", model.VM{Name: "fs01"}, &model.Computer{SID: sid + "1110", Name: "FS01"}},
		{"label is a full name", model.VM{Name: "FS01.contoso.local"}, &model.Computer{SID: sid + "1110", Name: "FS01"}},
		{"guest contradicts the label", model.VM{Name: "DC01", Guest: guest("web01.contoso.local")}, nil},
		{"guest outside a domain", model.VM{Name: "DC01", Guest: guest("DC01")}, nil},
		{"guest of another domain", model.VM{Name: "x", Guest: guest("dc01.fabrikam.local")}, nil},
		{"only a part of the name matches", model.VM{Name: "DC01 copy"}, nil},
		{"no name at all", model.VM{}, nil},
	}
	for _, tt := range tests {
		h := hv01(tt.vm)
		Host(contoso(), h)
		got := h.VMs[0].Computer
		if (got == nil) != (tt.want == nil) || got != nil && *got != *tt.want {
			t.Errorf("%s: got %+v, want %+v", tt.name, got, tt.want)
		}
		if h.Status != model.StatusOK || h.ComputerSID != sid+"1105" {
			t.Errorf("%s: host %+v", tt.name, h)
		}
	}
}

func TestSeveralComputersWithOneName(t *testing.T) {
	dir := contoso()
	twin := computer("DC01", "1300")
	twin.Name, twin.DN = "OLD01", "CN=OLD01"
	dir.computers = append(dir.computers, twin)

	h := hv01(model.VM{Name: "DC01", Guest: guest("dc01.contoso.local")})
	Host(dir, h)
	if h.VMs[0].Computer != nil || h.Status != model.StatusPartial || h.ComputerSID == "" {
		t.Errorf("the conflict is not visible: %+v", h)
	}

	dir.computers[len(dir.computers)-1].Disabled = true
	h = hv01(model.VM{Name: "DC01", Guest: guest("dc01.contoso.local")})
	Host(dir, h)
	if c := h.VMs[0].Computer; c == nil || c.SID != sid+"1000" || h.Status != model.StatusOK {
		t.Errorf("a disabled account got in the way: %+v", h)
	}
}

func TestHostComputer(t *testing.T) {
	tests := []struct {
		name   string
		host   model.Host
		sid    string
		status model.HostStatus
	}{
		{"unreachable, full name", model.Host{Target: "HV01.contoso.local", Status: model.StatusUnreachable}, sid + "1105", model.StatusUnreachable},
		{"unreachable, short name", model.Host{Target: "hv01", Status: model.StatusTimeout}, sid + "1105", model.StatusTimeout},
		{"unreachable, address", model.Host{Target: "192.0.2.10", Status: model.StatusUnreachable}, "", model.StatusUnreachable},
		{"other DNS suffix", model.Host{Name: "HV01", FQDN: "hv01.corp.example", Domain: "contoso.local", Status: model.StatusOK}, sid + "1105", model.StatusOK},
		{"other domain", model.Host{Name: "HV01", FQDN: "hv01.fabrikam.local", Domain: "fabrikam.local", Status: model.StatusOK}, "", model.StatusPartial},
		{"not in the directory", model.Host{Name: "HV09", FQDN: "hv09.contoso.local", Domain: "contoso.local", Status: model.StatusOK}, "", model.StatusPartial},
		{"workgroup", model.Host{Name: "HV01", Status: model.StatusOK}, "", model.StatusOK},
	}
	for _, tt := range tests {
		Host(contoso(), &tt.host)
		if tt.host.ComputerSID != tt.sid || tt.host.Status != tt.status {
			t.Errorf("%s: got %q %s, want %q %s", tt.name, tt.host.ComputerSID, tt.host.Status, tt.sid, tt.status)
		}
	}
}

func TestAdminsWithoutSID(t *testing.T) {
	for name, tt := range map[string]struct {
		member string
		sid    string
		status model.HostStatus
	}{
		"found":        {`contoso\HyperV-Operators`, sid + "1201", model.StatusOK},
		"missing":      {`CONTOSO\nobody`, "", model.StatusPartial},
		"other domain": {`FABRIKAM\HyperV-Operators`, "", model.StatusPartial},
	} {
		h := hv01()
		h.Status = model.StatusPartial
		h.Parts = []model.Part{{Name: model.PartAdmins, Status: model.PartFailed, Error: "no SID"}}
		h.HyperVAdmins = []model.Principal{{SID: "S-1-1-0"}, {Name: tt.member}}
		Host(contoso(), h)
		if h.HyperVAdmins[1].SID != tt.sid || h.Status != tt.status || h.PartOK(model.PartAdmins) != (tt.sid != "") {
			t.Errorf("%s: got %+v", name, h)
		}
	}
}

func TestDirectoryFailureKeepsTheHost(t *testing.T) {
	dir := contoso()
	dir.err = errors.New("connection reset")
	h := hv01(model.VM{Name: "DC01"})
	Host(dir, h)
	if h.Status != model.StatusPartial || len(h.VMs) != 1 || h.PartOK("directory") {
		t.Errorf("got %+v", h)
	}
}
