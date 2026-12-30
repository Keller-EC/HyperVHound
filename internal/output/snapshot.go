// Package output writes the collected data to disk.
package output

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Keller-EC/HyperVHound/internal/model"
)

// WriteSnapshot saves the snapshot as <dir>/<target>.json and returns the
// path. An interrupted write leaves no partial file under that name.
func WriteSnapshot(dir string, s model.Snapshot) (string, error) {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encode snapshot: %w", err)
	}
	// The files describe the infrastructure, so only the owner may read them.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create output directory: %w", err)
	}
	path := filepath.Join(dir, fileName(s.Host.Target))
	if err := writeFile(path, append(data, '\n')); err != nil {
		return "", fmt.Errorf("write snapshot: %w", err)
	}
	return path, nil
}

func writeFile(path string, data []byte) (err error) {
	// CreateTemp makes files with mode 0600.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// fileName replaces everything that is special in paths, such as the colons
// of an IPv6 address.
func fileName(target string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '.':
			return r
		}
		return '_'
	}, target) + ".json"
}

// ReadSnapshots loads all snapshots of a directory.
func ReadSnapshots(dir string) ([]model.Snapshot, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read snapshots: %w", err)
	}
	var snapshots []model.Snapshot
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, fmt.Errorf("read snapshot: %w", err)
		}
		var s model.Snapshot
		if err := json.Unmarshal(data, &s); err != nil {
			return nil, fmt.Errorf("read snapshot %s: %w", e.Name(), err)
		}
		if s.FormatVersion != model.FormatVersion {
			return nil, fmt.Errorf("snapshot %s has format version %d, this program reads version %d",
				e.Name(), s.FormatVersion, model.FormatVersion)
		}
		snapshots = append(snapshots, s)
	}
	if len(snapshots) == 0 {
		return nil, fmt.Errorf("no snapshots in %s", dir)
	}
	return snapshots, nil
}
