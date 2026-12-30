package cli

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestReadTargets(t *testing.T) {
	file := filepath.Join(t.TempDir(), "hosts.txt")
	text := "\ufeffHV01.contoso.local\r\n\r\n# old servers\r\nhv02  # the second one\r\n192.0.2.10\r\nfe80::1%eth0"
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := readTargets([]string{"HV02", " HV03 ", "hv03"}, file)
	want := []string{"HV02", "HV03", "HV01.contoso.local", "192.0.2.10", "fe80::1%eth0"}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got %q, %v", got, err)
	}
	for _, bad := range []string{"", " ", "HV01 HV02", "HV01;HV02", "10.0.0.0/24", `CONTOSO\HV01`, "HV\x0001"} {
		if got, err := readTargets([]string{bad}, ""); err == nil {
			t.Errorf("%q was accepted as %q", bad, got)
		}
	}
}
