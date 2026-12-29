package output

import (
	"os"
	"testing"
	"time"

	"github.com/Keller-EC/HyperVHound/internal/model"
	"github.com/Keller-EC/HyperVHound/internal/runner"
)

func TestWriteReport(t *testing.T) {
	start := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)
	admins := model.Part{Name: model.PartAdmins, Status: model.PartOK}
	path, err := WriteReport(t.TempDir(), Report{
		ToolVersion: "v0.0.1", Domain: "contoso.local", Started: start, Finished: start.Add(12 * time.Second),
		Hints:    map[model.HostStatus]string{model.StatusUnreachable: "open the ports"},
		Warnings: []string{"2 machines report the name of the computer X"},
		Results: []runner.Result{
			{Duration: 1240 * time.Millisecond, Host: model.Host{Target: "192.0.2.10", Name: "HV01", Status: model.StatusOK, Parts: []model.Part{admins},
				HyperVAdmins: []model.Principal{{SID: "S-1-1-0"}},
				VMs:          []model.VM{{ID: "A", Computer: &model.Computer{ByGuestName: true}}, {ID: "B", Computer: &model.Computer{}}}}},
			{Duration: 5 * time.Second, Host: model.Host{Target: "HV02", Status: model.StatusUnreachable, Error: "host is unreachable\ntimeout"}},
			{Duration: 2 * time.Second, Host: model.Host{Target: "HV03", Name: "HV03", Status: model.StatusPartial,
				Parts: []model.Part{{Name: model.PartAdmins, Status: model.PartFailed, Error: "port closed"}}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := `HyperVHound v0.0.1
started:  2026-01-02T10:00:00Z
duration: 12s
domain:   contoso.local

hosts: 3 (ok 1, partial 1, unreachable 1), virtual machines: 2

TARGET      HOST  STATUS       MACHINES  IN AD  ADMINS  TIME
192.0.2.10  HV01  ok           2         1      1       1.2s
HV02        -     unreachable  -         -      -       5s
HV03        HV03  partial      0         0      -       2s

PARTIAL
- HV03: admins failed: port closed

UNREACHABLE
hint: open the ports
- HV02: host is unreachable; timeout

WARNINGS OF THE GRAPH
- 2 machines report the name of the computer X
`
	if string(got) != want {
		t.Errorf("got:\n%s", got)
	}
}
