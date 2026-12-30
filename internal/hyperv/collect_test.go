package hyperv

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/Keller-EC/HyperVHound/internal/model"
	"github.com/Keller-EC/HyperVHound/internal/wmi"
)

// fakeHost answers queries from memory, by class name.
type fakeHost struct {
	rows   map[string][]wmi.Object
	errors map[string]error
	asked  []string
}

func (f *fakeHost) Close(context.Context) error { return nil }

func (f *fakeHost) Query(_ context.Context, _, wql string) ([]wmi.Object, error) {
	_, from, _ := strings.Cut(wql, " FROM ")
	class, _, _ := strings.Cut(from, " ")
	f.asked = append(f.asked, wql)
	return f.rows[class], f.errors[class]
}

func loadHost(t *testing.T) *fakeHost {
	t.Helper()
	data, err := os.ReadFile("testdata/contoso-hv01.json")
	if err != nil {
		t.Fatal(err)
	}
	host := &fakeHost{errors: map[string]error{}}
	if err := json.Unmarshal(data, &host.rows); err != nil {
		t.Fatal(err)
	}
	// JSON has fewer types than WMI.
	for _, rows := range host.rows {
		for _, row := range rows {
			for name, value := range row {
				switch v := value.(type) {
				case float64:
					row[name] = uint16(v)
				case []any:
					items := make([]string, len(v))
					for i := range v {
						items[i] = v[i].(string)
					}
					row[name] = items
				}
			}
		}
	}
	return host
}

func ptr[T any](v T) *T { return &v }

func TestCollect(t *testing.T) {
	inv, err := Collect(context.Background(), loadHost(t))
	if err != nil {
		t.Fatal(err)
	}
	if inv.HostName != "HV01" || inv.FQDN != "hv01.contoso.local" || inv.Domain != "contoso.local" || inv.DomainController {
		t.Errorf("unexpected host: %+v", inv)
	}
	want := []model.VM{
		{
			ID: "11111111-AAAA-4AAA-8AAA-000000000001", Name: "DC01", State: "running", ReplicationMode: "none",
			Generation: ptr(2), ConfigVersion: "10.0", SecureBootEnabled: ptr(true),
			VTPMEnabled: ptr(false), ShieldingRequested: ptr(false), Shielded: ptr(false),
			Guest: &model.Guest{FQDN: "DC01.contoso.local", OSName: "Windows Server 2022 Standard", OSVersion: "10.0.20348"},
		},
		{
			// No security rows: the values stay unknown.
			ID: "11111111-AAAA-4AAA-8AAA-000000000002", Name: "FS01", State: "off", ReplicationMode: "replica",
			Generation: ptr(1), ConfigVersion: "5.0",
		},
		{
			ID: "11111111-AAAA-4AAA-8AAA-000000000003", Name: "SQL01", State: "running", ReplicationMode: "none",
			Generation: ptr(2), ConfigVersion: "10.0", SecureBootEnabled: ptr(true),
			VTPMEnabled: ptr(true), ShieldingRequested: ptr(true), Shielded: ptr(true),
		},
	}
	if !reflect.DeepEqual(inv.VMs, want) {
		got, _ := json.MarshalIndent(inv.VMs, "", "  ")
		t.Errorf("unexpected machines: %s", got)
	}
	for _, p := range inv.Parts {
		if p.Status != model.PartOK {
			t.Errorf("part %+v", p)
		}
	}
}

func TestCollectTellsNoRightsFromNoMachines(t *testing.T) {
	hostRow := wmi.Object{"Name": "HV01", "EnabledState": uint16(2)}

	noRights := &fakeHost{rows: map[string][]wmi.Object{"Msvm_ComputerSystem": {hostRow}}}
	if _, err := Collect(context.Background(), noRights); !errors.Is(err, ErrNoRights) {
		t.Errorf("got %v, want ErrNoRights", err)
	}

	stopped := &fakeHost{rows: map[string][]wmi.Object{"Win32_Service": {{"State": "Stopped"}}}}
	if _, err := Collect(context.Background(), stopped); !errors.Is(err, ErrServiceStopped) {
		t.Errorf("got %v, want ErrServiceStopped", err)
	}
	running := &fakeHost{rows: map[string][]wmi.Object{"Win32_Service": {{"State": "Running"}}}}
	if _, err := Collect(context.Background(), running); !errors.Is(err, ErrNoRights) {
		t.Errorf("got %v, want ErrNoRights", err)
	}
	empty := &fakeHost{rows: map[string][]wmi.Object{
		"Msvm_VirtualSystemManagementService": {{"Name": "vmms"}},
		"Msvm_ComputerSystem":                 {hostRow},
	}}
	inv, err := Collect(context.Background(), empty)
	if err != nil || len(inv.VMs) != 0 || inv.HostName != "HV01" {
		t.Errorf("got %+v, %v", inv, err)
	}
}

func TestCollectKeepsMachinesWhenPartsFail(t *testing.T) {
	host := loadHost(t)
	host.errors["Msvm_SecurityElement"] = errors.New("connection reset")
	host.errors["Msvm_SecuritySettingData"] = wmi.ErrClassNotFound

	inv, err := Collect(context.Background(), host)
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.VMs) != 3 || inv.VMs[0].Shielded != nil || inv.VMs[0].VTPMEnabled != nil || inv.VMs[0].Guest == nil {
		t.Errorf("unexpected machines: %+v", inv.VMs)
	}
	got := map[string]model.PartStatus{}
	for _, p := range inv.Parts {
		got[p.Name] = p.Status
	}
	want := map[string]model.PartStatus{
		"machines": model.PartOK, "settings": model.PartOK, "guests": model.PartOK, "computer": model.PartOK,
		"security": model.PartUnsupported, "shielding": model.PartFailed,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parts = %v", got)
	}
}

func TestQueriesDoNotReadFreeText(t *testing.T) {
	host := loadHost(t)
	if _, err := Collect(context.Background(), host); err != nil {
		t.Fatal(err)
	}
	for _, wql := range host.asked {
		for _, banned := range []string{"*", "Notes", "GuestExchangeItems"} {
			if strings.Contains(wql, banned) {
				t.Errorf("query reads %s: %s", banned, wql)
			}
		}
	}
}

func TestEnumName(t *testing.T) {
	for value, want := range map[any]string{uint16(3): "off", uint16(99): "other_99", nil: ""} {
		if got := enumName(wmi.Object{"EnabledState": value}, "EnabledState", stateNames); got != want {
			t.Errorf("%v: got %q, want %q", value, got, want)
		}
	}
}

func TestCollectDomainRole(t *testing.T) {
	for role, want := range map[uint16]struct {
		domain string
		dc     bool
	}{0: {"", false}, 2: {"", false}, 3: {"contoso.local", false}, 4: {"contoso.local", true}, 5: {"contoso.local", true}} {
		host := loadHost(t)
		host.rows["Win32_ComputerSystem"][0]["DomainRole"] = role
		inv, err := Collect(context.Background(), host)
		if err != nil {
			t.Fatal(err)
		}
		if inv.Domain != want.domain || inv.DomainController != want.dc || (inv.FQDN != "") != (want.domain != "") {
			t.Errorf("role %d: %q %q %v", role, inv.Domain, inv.FQDN, inv.DomainController)
		}
	}
}
