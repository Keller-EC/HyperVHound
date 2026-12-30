package output

import (
	"archive/zip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Keller-EC/HyperVHound/internal/graph"
	"github.com/Keller-EC/HyperVHound/internal/model"
)

func archiveFiles(t *testing.T, path string) []string {
	t.Helper()
	archive, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = archive.Close() }()
	var names []string
	for _, f := range archive.File {
		names = append(names, f.Name)
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		if !json.Valid(data) {
			t.Errorf("%s is not valid JSON", f.Name)
		}
	}
	return names
}

func TestWriteGraph(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	host := model.Host{Name: "HV01", Status: model.StatusOK}
	for sid, want := range map[string][]string{
		"": {"20260102030405_hyperv.json"}, // no links to AD, no empty file
		"S-1-5-21-1111111111-2222222222-3333333333-1105": {"20260102030405_hyperv.json", "20260102030405_ad_links.json"},
	} {
		host.ComputerSID = sid
		paths, err := WriteGraph(t.TempDir(), graph.Build([]model.Snapshot{{Host: host}}), now)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, path := range paths {
			got = append(got, filepath.Base(path))
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !json.Valid(data) {
				t.Errorf("%s is not valid JSON", path)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("SID %q: files = %v, want %v", sid, got, want)
		}
	}
}

func TestWriteSchema(t *testing.T) {
	path, err := WriteSchema(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got := archiveFiles(t, path); !slices.Equal(got, []string{"schema.json", "pz_rules.json", "saved_queries.json"}) {
		t.Errorf("files = %v", got)
	}
}

func TestReadSnapshots(t *testing.T) {
	dir := t.TempDir()
	if _, err := ReadSnapshots(dir); err == nil {
		t.Error("an empty directory was accepted")
	}
	want := model.Snapshot{FormatVersion: model.FormatVersion, Host: model.Host{Target: "HV01", Status: model.StatusOK}}
	if _, err := WriteSnapshot(dir, want); err != nil {
		t.Fatal(err)
	}
	got, err := ReadSnapshots(dir)
	if err != nil || len(got) != 1 || got[0].Host.Target != "HV01" {
		t.Errorf("got %+v, %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.json"), []byte(`{"format_version": 99}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSnapshots(dir); err == nil || !strings.Contains(err.Error(), "version 99") {
		t.Errorf("got %v", err)
	}
}
