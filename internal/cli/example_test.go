package cli

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/Keller-EC/HyperVHound/internal/graph"
	"github.com/Keller-EC/HyperVHound/internal/output"
)

// The README promises a path from ALICE to the domain in the example data.
func TestExampleHasThePath(t *testing.T) {
	const dir = "../../examples/contoso/"
	snapshots, err := output.ReadSnapshots(dir + "raw")
	if err != nil {
		t.Fatal(err)
	}
	result := graph.Build(snapshots)
	if len(result.Warnings) > 0 {
		t.Errorf("warnings: %q", result.Warnings)
	}
	next := map[string][]string{}
	for _, e := range slices.Concat(result.HyperV.Graph.Edges, result.ADLinks.Graph.Edges) {
		if e.Kind != graph.KindHostsVM && e.Kind != graph.KindPossible {
			next[e.Start.Value] = append(next[e.Start.Value], e.End.Value)
		}
	}
	for _, g := range readExample(t, dir+"ad/groups.json") {
		for _, m := range g.Members {
			next[m.ObjectIdentifier] = append(next[m.ObjectIdentifier], g.ObjectIdentifier)
		}
	}
	ids := map[string]string{}
	for _, file := range []string{"users", "computers"} {
		for _, o := range readExample(t, dir+"ad/"+file+".json") {
			ids[o.Properties.Name] = o.ObjectIdentifier
		}
	}
	for _, tt := range []struct {
		from, to string
		want     bool
	}{
		{"ALICE@CONTOSO.LOCAL", "DC01.CONTOSO.LOCAL", true},
		{"BOB@CONTOSO.LOCAL", "DC01.CONTOSO.LOCAL", false},
		{"ALICE@CONTOSO.LOCAL", "SQL01.CONTOSO.LOCAL", false}, // shielded
		{"ALICE@CONTOSO.LOCAL", "FS01.CONTOSO.LOCAL", false},  // off, only the label matches
		{"HV02.CONTOSO.LOCAL", "WEB01.CONTOSO.LOCAL", true},
	} {
		if ids[tt.from] == "" || ids[tt.to] == "" {
			t.Fatalf("%s or %s is not in the example", tt.from, tt.to)
		}
		seen := map[string]bool{ids[tt.from]: true}
		for queue := []string{ids[tt.from]}; len(queue) > 0; queue = queue[1:] {
			for _, id := range next[queue[0]] {
				if !seen[id] {
					seen[id] = true
					queue = append(queue, id)
				}
			}
		}
		if seen[ids[tt.to]] != tt.want {
			t.Errorf("path from %s to %s: %v", tt.from, tt.to, !tt.want)
		}
	}
}

type exampleObject struct {
	ObjectIdentifier string
	Properties       struct{ Name string }
	Members          []struct{ ObjectIdentifier string }
}

func readExample(t *testing.T, path string) []exampleObject {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file struct{ Data []exampleObject }
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	return file.Data
}
