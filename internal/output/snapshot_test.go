package output

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Keller-EC/HyperVHound/internal/model"
)

func TestWriteSnapshot(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "raw")
	shielded := false
	want := model.Snapshot{
		FormatVersion: model.FormatVersion,
		CollectedAt:   time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		Host: model.Host{Target: "HV01", Status: model.StatusOK, VMs: []model.VM{
			{ID: "11111111-AAAA-4AAA-8AAA-000000000001", Name: "DC01", Shielded: &shielded},
		}},
	}
	// The second write replaces the first.
	for range 2 {
		if _, err := WriteSnapshot(dir, want); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "HV01.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got model.Snapshot
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
	// Unknown values must be absent, a known "false" must be present.
	if s := string(data); !strings.Contains(s, `"shielded": false`) || strings.Contains(s, "vtpm_enabled") {
		t.Errorf("unexpected fields: %s", s)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Errorf("temporary files left: %v, %v", files, err)
	}
}

func TestFileNameStaysInsideDirectory(t *testing.T) {
	for target, want := range map[string]string{
		"hv01.contoso.local": "hv01.contoso.local.json",
		"fe80::1":            "fe80__1.json",
		`..\..\evil`:         ".._.._evil.json",
		"../evil":            ".._evil.json",
	} {
		if got := fileName(target); got != want {
			t.Errorf("%q: got %q, want %q", target, got, want)
		}
	}
}
