package graph

import (
	"bytes"
	"encoding/json"
	"flag"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Keller-EC/HyperVHound/internal/model"
	"github.com/Keller-EC/HyperVHound/schema"
)

var update = flag.Bool("update", false, "rewrite the golden files")

func loadSnapshots(t *testing.T) []model.Snapshot {
	t.Helper()
	files, err := filepath.Glob("testdata/raw/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no snapshots: %v", err)
	}
	var snapshots []model.Snapshot
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var s model.Snapshot
		if err := json.Unmarshal(data, &s); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		snapshots = append(snapshots, s)
	}
	return snapshots
}

func TestBuildMatchesGoldenFiles(t *testing.T) {
	result := Build(loadSnapshots(t))
	for name, doc := range map[string]Document{"hyperv.json": result.HyperV, "ad_links.json": result.ADLinks} {
		got, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, '\n')
		path := filepath.Join("testdata", name)
		if *update {
			if err := os.WriteFile(path, got, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s changed, run go test ./internal/graph -update and check the diff:\n%s", name, got)
		}
	}
	// HV01: an older snapshot and a service account. HV02: an admin without a
	// SID. HV04: no computer SID. One host that was not identified.
	if len(result.Warnings) != 5 {
		t.Errorf("warnings = %q", result.Warnings)
	}
}

func TestBuildPrefersCollectedSnapshot(t *testing.T) {
	good := model.Host{Target: "HV01", Name: "HV01", Status: model.StatusOK, VMs: []model.VM{{ID: "A", Name: "DC01"}}}
	bad := model.Host{Target: "HV01", Name: "HV01", Status: model.StatusTimeout}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	result := Build([]model.Snapshot{{CollectedAt: now.Add(time.Hour), Host: bad}, {CollectedAt: now, Host: good}})
	if n := len(result.HyperV.Graph.Nodes); n != 2 {
		t.Errorf("got %d nodes, want the host and its machine", n)
	}
}

func TestShieldingDecidesTheRelationship(t *testing.T) {
	yes, no := true, false
	for _, tt := range []struct {
		shielded, requested *bool
		want                string
	}{
		{nil, nil, KindControlsVM}, {&no, &no, KindControlsVM}, {&yes, &yes, KindHostsVM},
		{nil, &yes, KindHostsVM}, // a machine that is off
		{nil, &no, KindControlsVM},
		{&no, &yes, KindControlsVM},
	} {
		host := model.Host{Name: "HV01", Status: model.StatusOK, VMs: []model.VM{{ID: "A", Shielded: tt.shielded, ShieldingRequested: tt.requested}}}
		result := Build([]model.Snapshot{{Host: host}})
		if edges := result.HyperV.Graph.Edges; len(edges) != 1 || edges[0].Kind != tt.want {
			t.Errorf("got %+v, want %s", edges, tt.want)
		}
		_, known := result.HyperV.Graph.Nodes[0].Properties["shielded"]
		if known != (tt.shielded != nil) {
			t.Errorf("shielded property present: %v", known)
		}
	}
}

func TestNotesAreAnnounced(t *testing.T) {
	host := model.Host{ComputerSID: "S-1-5-21-1-2-3-1105", Status: model.StatusOK, VMs: []model.VM{{ID: "A", Notes: "Owner: Alice"}, {ID: "B"}}}
	result := Build([]model.Snapshot{{Host: host}})
	var notes []any
	for _, n := range result.HyperV.Graph.Nodes {
		if v, ok := n.Properties["notes"]; ok {
			notes = append(notes, v)
		}
	}
	if len(notes) != 1 || notes[0] != "Owner: Alice" {
		t.Errorf("notes = %q", notes)
	}
	if len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "machines with notes: 1") || strings.Contains(result.Warnings[0], "Alice") {
		t.Errorf("warnings = %q", result.Warnings)
	}
}

// Rules from https://bloodhound.specterops.io/opengraph/developer/nodes
func TestDocumentsFollowBloodHoundRules(t *testing.T) {
	property := regexp.MustCompile(`^[a-z0-9]+$`)
	result := Build(loadSnapshots(t))
	ids := map[string]bool{}
	for _, n := range result.HyperV.Graph.Nodes {
		if ids[n.ID] {
			t.Errorf("duplicate node %s", n.ID)
		}
		ids[n.ID] = true
		if strings.Contains(n.ID, ":") || n.ID != strings.ToUpper(n.ID) {
			t.Errorf("bad ID %q", n.ID)
		}
		for name, value := range n.Properties {
			if !property.MatchString(name) || name == "objectid" {
				t.Errorf("bad property name %q", name)
			}
			switch value.(type) {
			case string, int, bool:
			default:
				t.Errorf("%s: unsupported type %T", name, value)
			}
		}
	}
	for _, e := range result.HyperV.Graph.Edges {
		if !ids[e.Start.Value] || !ids[e.End.Value] {
			t.Errorf("edge to a node outside the file: %+v", e)
		}
	}
	if result.ADLinks.Metadata != nil || len(result.ADLinks.Graph.Nodes) != 0 {
		t.Error("the file with AD links must not claim AD nodes")
	}
}

func TestSchemaDefinesAllKinds(t *testing.T) {
	var s struct {
		Schema            struct{ Namespace string }
		NodeKinds         []struct{ Name string } `json:"node_kinds"`
		RelationshipKinds []struct {
			Name          string
			IsTraversable *bool `json:"is_traversable"`
		} `json:"relationship_kinds"`
	}
	if err := json.Unmarshal(schema.Definition, &s); err != nil {
		t.Fatal(err)
	}
	var nodes []string
	for _, k := range s.NodeKinds {
		nodes = append(nodes, k.Name)
	}
	if want := []string{KindHost, KindVM}; !slices.Equal(nodes, want) {
		t.Errorf("node kinds = %v, want %v", nodes, want)
	}
	traversable := map[string]bool{}
	for _, k := range s.RelationshipKinds {
		if k.IsTraversable == nil {
			t.Fatalf("%s: is_traversable is not set", k.Name)
		}
		traversable[k.Name] = *k.IsTraversable
	}
	want := map[string]bool{KindAdminOf: true, KindRuns: true, KindControlsVM: true, KindHostsVM: false, KindGuestIs: true, KindPossible: false}
	for kind, value := range want {
		if got, ok := traversable[kind]; !ok || got != value {
			t.Errorf("%s: traversable = %v, defined = %v", kind, got, ok)
		}
	}
	if len(traversable) != len(want) {
		t.Errorf("the schema has kinds that are never created: %v", traversable)
	}
	for _, kind := range append(nodes, KindAdminOf, KindRuns, KindControlsVM, KindHostsVM, KindGuestIs, KindPossible) {
		if !strings.HasPrefix(kind, s.Schema.Namespace+"_") {
			t.Errorf("%s is outside the namespace %s", kind, s.Schema.Namespace)
		}
	}
}

func TestAdminRelationships(t *testing.T) {
	const user = "S-1-5-21-1111111111-2222222222-3333333333-1201"
	tests := []struct {
		name string
		host model.Host
		want []string
	}{
		{"domain account, listed twice", model.Host{Domain: "contoso.local", HyperVAdmins: []model.Principal{{SID: user}, {SID: user}}}, []string{user}},
		{"local account", model.Host{HyperVAdmins: []model.Principal{{SID: "S-1-5-21-4-5-6-1001", Local: true}}}, nil},
		{"everyone in a domain", model.Host{Domain: "contoso.local", HyperVAdmins: []model.Principal{{SID: "S-1-1-0"}, {SID: "S-1-5-11"}}},
			[]string{"CONTOSO.LOCAL-S-1-1-0", "CONTOSO.LOCAL-S-1-5-11"}},
		{"everyone in a workgroup", model.Host{HyperVAdmins: []model.Principal{{SID: "S-1-1-0"}}}, nil},
		{"service account", model.Host{Domain: "contoso.local", HyperVAdmins: []model.Principal{{SID: "S-1-5-80-1-2-3-4-5"}}}, nil},
		{"domain controller", model.Host{Domain: "contoso.local", DomainController: true, HyperVAdmins: []model.Principal{{SID: user}}},
			[]string{"CONTOSO.LOCAL-S-1-5-32-578"}},
	}
	for _, tt := range tests {
		tt.host.Name, tt.host.Status = "HV01", model.StatusOK
		var got []string
		for _, e := range Build([]model.Snapshot{{Host: tt.host}}).ADLinks.Graph.Edges {
			if e.Kind != KindAdminOf || e.End.Value != "HV01-HYPERV" {
				t.Errorf("%s: unexpected edge %+v", tt.name, e)
			}
			got = append(got, e.Start.Value)
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestMachinesWithTheSameGuestStayTraversable(t *testing.T) {
	const dc, fs = "S-1-5-21-1111111111-2222222222-3333333333-1000", "S-1-5-21-1111111111-2222222222-3333333333-1110"
	machine := func(id, sid string, byGuest bool) model.VM {
		return model.VM{ID: id, Computer: &model.Computer{SID: sid, ByGuestName: byGuest}}
	}
	result := Build([]model.Snapshot{
		{Host: model.Host{Name: "HV01", Status: model.StatusOK, VMs: []model.VM{machine("A", dc, true), machine("B", fs, true)}}},
		{Host: model.Host{Name: "HV02", Status: model.StatusOK, VMs: []model.VM{machine("C", dc, true), machine("D", fs, false)}}},
	})
	got := map[string]any{}
	for _, e := range result.ADLinks.Graph.Edges {
		got[e.Start.Value+" "+e.Kind] = e.Properties["ambiguous"]
	}
	want := map[string]any{
		"HV01-A HyperV_GuestIs": true, "HV02-C HyperV_GuestIs": true,
		"HV01-B HyperV_GuestIs": false, "HV02-D HyperV_PossibleGuest": nil,
	}
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if !slices.ContainsFunc(result.Warnings, func(w string) bool { return strings.Contains(w, dc) }) {
		t.Errorf("no warning about %s: %q", dc, result.Warnings)
	}
}
