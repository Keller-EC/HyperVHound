package localgroup

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/Keller-EC/HyperVHound/internal/model"
	"github.com/Keller-EC/HyperVHound/internal/wmi"
)

const machine = "S-1-5-21-4444444444-5555555555-6666666666"

type fakeWMI map[string][]wmi.Object

func (f fakeWMI) Query(_ context.Context, ns, wql string) ([]wmi.Object, error) {
	if ns != namespace {
		return nil, errors.New("wrong namespace")
	}
	rows, ok := f[wql]
	if !ok {
		return nil, errors.New("unexpected query: " + wql)
	}
	return rows, nil
}

func noSAMR(context.Context) ([]model.Principal, error) { return nil, errors.New("port closed") }

func ref(class, domain, name string) wmi.Object {
	return wmi.Object{"PartComponent": `\\HV01\root\cimv2:` + class + `.Domain="` + domain + `",Name="` + name + `"`}
}

// A German host: neither the group name nor the quoting may matter.
func hostWith(members ...wmi.Object) fakeWMI {
	return fakeWMI{
		`SELECT Domain, Name FROM Win32_Group WHERE LocalAccount = TRUE AND SID = "S-1-5-32-578"`:                                         {{"Domain": "HV01", "Name": "Hyper-V-Administratoren"}},
		`SELECT PartComponent FROM Win32_GroupUser WHERE GroupComponent = "Win32_Group.Domain=\"HV01\",Name=\"Hyper-V-Administratoren\""`: members,
		`SELECT SID FROM Win32_UserAccount WHERE Domain = "HV01" AND Name = "backup"`:                                                     {{"SID": machine + "-1001"}},
		`SELECT SID FROM Win32_SystemAccount WHERE Domain = "HV01" AND Name = "Everyone"`:                                                 {{"SID": "S-1-1-0"}},
		`SELECT SID FROM Win32_Group WHERE Domain = "CONTOSO" AND Name = "HyperV-Operators"`:                                              nil,
		`SELECT SID FROM Win32_Group WHERE Domain = "CONTOSO" AND Name = "a\"b\\c"`:                                                       nil,
	}
}

func TestReadPrefersSAMR(t *testing.T) {
	want := []model.Principal{{SID: "S-1-1-0"}}
	got, err := Read(context.Background(), func(context.Context) ([]model.Principal, error) { return want, nil }, fakeWMI{})
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestReadFallsBackToWMI(t *testing.T) {
	got, err := Read(context.Background(), noSAMR, hostWith(ref("Win32_UserAccount", "HV01", "backup"), ref("Win32_SystemAccount", "HV01", "Everyone")))
	if err != nil {
		t.Fatal(err)
	}
	want := []model.Principal{
		{SID: machine + "-1001", Name: `HV01\backup`, Local: true},
		{SID: "S-1-1-0", Name: `HV01\Everyone`},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

func TestReadReportsMembersWithoutSID(t *testing.T) {
	got, err := Read(context.Background(), noSAMR, hostWith(ref("Win32_Group", "CONTOSO", "HyperV-Operators"), ref("Win32_Group", "CONTOSO", `a\"b\\c`)))
	if err == nil || !strings.Contains(err.Error(), `CONTOSO\HyperV-Operators`) || !strings.Contains(err.Error(), "port closed") {
		t.Errorf("unexpected error %v", err)
	}
	want := []model.Principal{{Name: `CONTOSO\HyperV-Operators`}, {Name: `CONTOSO\a"b\c`}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

func TestReadRejectsStrangeReference(t *testing.T) {
	for _, bad := range []string{"", `x:Win32_Group.Domain="A",Name="B" OR Name="C"`} {
		if _, err := Read(context.Background(), noSAMR, hostWith(wmi.Object{"PartComponent": bad})); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestPrincipalsSeparateLocalAccounts(t *testing.T) {
	got := principals([]string{machine + "-1001", machine + "0-1001", "S-1-5-21-1-2-3-1104"}, machine)
	for i, want := range []bool{true, false, false} {
		if got[i].Local != want {
			t.Errorf("%s: local = %v", got[i].SID, got[i].Local)
		}
	}
}
