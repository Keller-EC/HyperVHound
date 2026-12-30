package output

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Keller-EC/HyperVHound/internal/graph"
	"github.com/Keller-EC/HyperVHound/schema"
)

type file struct {
	name string
	data []byte
}

// WriteGraph saves the graph as one or two JSON files and returns their paths.
//
// The files must stay separate. In one ZIP archive both refer to the host
// nodes, one with a source kind and one without. BloodHound 9.11.2 then fails
// with "ON CONFLICT DO UPDATE command cannot affect row a second time", drops
// all relationships and still reports the upload as complete.
func WriteGraph(dir string, r graph.Result, now time.Time) ([]string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create output directory: %w", err)
	}
	var paths []string
	for _, f := range []struct {
		name string
		doc  graph.Document
	}{{"hyperv", r.HyperV}, {"ad_links", r.ADLinks}} {
		if len(f.doc.Graph.Nodes)+len(f.doc.Graph.Edges) == 0 {
			continue
		}
		data, err := json.MarshalIndent(f.doc, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("encode %s: %w", f.name, err)
		}
		path := filepath.Join(dir, now.UTC().Format("20060102150405")+"_"+f.name+".json")
		if err := writeFile(path, append(data, '\n')); err != nil {
			return nil, fmt.Errorf("write %s: %w", f.name, err)
		}
		paths = append(paths, path)
	}
	return paths, nil
}

// WriteSchema saves the BloodHound extension bundle and returns its path.
func WriteSchema(dir string) (string, error) {
	var s struct {
		Schema struct{ Version string }
	}
	if err := json.Unmarshal(schema.Definition, &s); err != nil {
		return "", fmt.Errorf("read the built-in schema: %w", err)
	}
	return writeArchive(dir, "hypervhound-schema-"+s.Schema.Version+".zip", []file{
		{"schema.json", schema.Definition},
		{"pz_rules.json", schema.TierZeroRules},
		{"saved_queries.json", schema.SavedQueries},
	})
}

func writeArchive(dir, name string, files []file) (string, error) {
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	for _, f := range files {
		w, err := archive.Create(f.name)
		if err != nil {
			return "", fmt.Errorf("add %s: %w", f.name, err)
		}
		if _, err := w.Write(f.data); err != nil {
			return "", fmt.Errorf("add %s: %w", f.name, err)
		}
	}
	if err := archive.Close(); err != nil {
		return "", fmt.Errorf("finish archive: %w", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create output directory: %w", err)
	}
	path := filepath.Join(dir, name)
	if err := writeFile(path, buf.Bytes()); err != nil {
		return "", fmt.Errorf("write archive: %w", err)
	}
	return path, nil
}
