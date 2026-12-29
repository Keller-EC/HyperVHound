package cli

import (
	"bytes"
	"io"
	"path/filepath"
	"strings"
	"testing"
)

func execute(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	var out, errOut bytes.Buffer
	cmd := NewRootCommand("dev")
	cmd.SetIn(strings.NewReader(""))
	cmd.SetOut(&out)
	cmd.SetErr(io.Writer(&errOut))
	cmd.SetArgs(args)
	err = cmd.Execute()
	return out.String(), errOut.String(), err
}

func TestBuildCommand(t *testing.T) {
	dir := t.TempDir()
	stdout, stderr, err := execute(t, "build", "--from-raw", "../graph/testdata/raw", "-o", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout, "_ad_links.json") || !strings.Contains(stderr, "192.0.2.50: skipped") {
		t.Errorf("stdout = %q, stderr = %q", stdout, stderr)
	}
	if files, _ := filepath.Glob(filepath.Join(dir, "*.json")); len(files) != 2 {
		t.Errorf("files = %v", files)
	}
	if _, _, err := execute(t, "build", "--from-raw", t.TempDir()); err == nil {
		t.Error("an empty directory was accepted")
	}
}

func TestSchemaCommand(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := execute(t, "schema", "-o", dir); err != nil {
		t.Fatal(err)
	}
	if files, _ := filepath.Glob(filepath.Join(dir, "hypervhound-schema-v*.zip")); len(files) != 1 {
		t.Errorf("archives = %v", files)
	}
}
