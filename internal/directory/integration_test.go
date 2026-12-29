package directory

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"
)

// The domain controller comes from testdata/samba.sh. Samba does not support
// the NTLM login of go-ldap, so these tests send a password. Connect never
// does that.
func openTest(t *testing.T, scheme, password string) (*Client, error) {
	t.Helper()
	server := os.Getenv("HYPERVHOUND_TEST_DC")
	if server == "" {
		t.Skip("HYPERVHOUND_TEST_DC is not set")
	}
	c, err := open(context.Background(), server, scheme, 5*time.Second)
	if err != nil {
		t.Fatalf("%s: %v", scheme, err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c, classifyLogin(c.conn.Bind("Administrator@contoso.local", password))
}

const testPassword = "Test-Passw0rd"

func TestIntegrationSchemes(t *testing.T) {
	for _, scheme := range []string{SchemeLDAPS, SchemeStartTLS} {
		c, err := openTest(t, scheme, testPassword)
		if err == nil {
			err = c.readDomain()
		}
		if err != nil || c.Domain() != "contoso.local" || c.NetBIOS() != "CONTOSO" {
			t.Errorf("%s: %v, %+v", scheme, err, c)
		}
	}
	if _, err := openTest(t, SchemeLDAP, testPassword); !errors.Is(err, ErrSigningRequired) {
		t.Errorf("login without TLS: %v", err)
	}
	if _, err := openTest(t, SchemeLDAPS, "wrong"); !errors.Is(err, ErrLoginFailed) {
		t.Errorf("wrong password: %v", err)
	}
}

func TestIntegrationSearch(t *testing.T) {
	c, err := openTest(t, SchemeLDAPS, testPassword)
	if err == nil {
		err = c.readDomain()
	}
	if err != nil {
		t.Fatal(err)
	}

	hosts, err := c.HyperVHosts()
	if err != nil {
		t.Fatal(err)
	}
	disabled := map[string]bool{}
	for _, h := range hosts {
		disabled[h.DNSName] = h.Disabled
	}
	if len(hosts) != 2 || disabled["HV01.contoso.local"] || !disabled["HV02.contoso.local"] {
		t.Errorf("hosts = %+v", hosts)
	}

	// More names than fit into one request, and one computer found twice.
	names := []string{"dc01.contoso.local", "*"}
	for len(names) < 2*batchSize {
		names = append(names, "missing.contoso.local")
	}
	computers, err := c.Computers(append(names, "hv01.contoso.local"), []string{"dc01"})
	if err != nil || len(computers) != 2 {
		t.Fatalf("computers = %+v, %v", computers, err)
	}
	records, err := c.HaveGuestRecord(computers)
	if err != nil {
		t.Fatal(err)
	}
	for _, computer := range computers {
		if records[computer.DN] != (computer.Name == "DC01") {
			t.Errorf("guest record of %s: %v", computer.Name, records[computer.DN])
		}
	}

	sids, err := c.AccountSIDs([]string{"hyperv-operators", "nobody"})
	if err != nil || len(sids) != 1 || sids["hyperv-operators"] == "" {
		t.Errorf("SIDs = %v, %v", sids, err)
	}
	if addresses, err := c.LookupHost(context.Background(), "dc01"); err != nil || len(addresses) == 0 {
		t.Errorf("addresses = %v, %v", addresses, err)
	}
}

// Workers resolve host names through one connection at the same time.
func TestIntegrationParallelLookups(t *testing.T) {
	c, err := openTest(t, SchemeLDAPS, testPassword)
	if err == nil {
		err = c.readDomain()
	}
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if addresses, err := c.LookupHost(context.Background(), "dc01"); err != nil || len(addresses) == 0 {
				t.Errorf("addresses = %v, %v", addresses, err)
			}
			if found, err := c.Computers([]string{"hv01.contoso.local"}, nil); err != nil || len(found) != 1 || found[0].Name != "HV01" {
				t.Errorf("computers = %v, %v", found, err)
			}
		})
	}
	wg.Wait()
}
