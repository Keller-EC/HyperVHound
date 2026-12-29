// Package hyperv reads the virtual machines of one Hyper-V host.
package hyperv

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/Keller-EC/HyperVHound/internal/model"
	"github.com/Keller-EC/HyperVHound/internal/wmi"
)

const namespace = `root\virtualization\v2`

// Properties are listed one by one: Notes and GuestExchangeItems hold free
// text of administrators, sometimes with passwords, and must not be read.
const (
	queryRights   = "SELECT Name FROM Msvm_VirtualSystemManagementService"
	queryMachines = "SELECT Name, ElementName, EnabledState, ReplicationMode FROM Msvm_ComputerSystem"
	// Without the filter the class also returns templates and checkpoints.
	querySettings  = "SELECT VirtualSystemIdentifier, VirtualSystemSubType, Version, SecureBootEnabled FROM Msvm_VirtualSystemSettingData WHERE VirtualSystemType = 'Microsoft:Hyper-V:System:Realized'"
	querySecurity  = "SELECT InstanceID, TpmEnabled, ShieldingRequested FROM Msvm_SecuritySettingData"
	queryShielding = "SELECT SystemName, Shielded FROM Msvm_SecurityElement"
	queryGuests    = "SELECT SystemName, GuestIntrinsicExchangeItems FROM Msvm_KvpExchangeComponent"
)

// ErrNoRights means that Hyper-V hides its objects from the account.
var ErrNoRights = errors.New("the account has no Hyper-V rights on this host")

// Querier runs read-only WQL queries against a single host.
type Querier interface {
	Query(ctx context.Context, namespace, wql string) ([]wmi.Object, error)
	Close(ctx context.Context) error
}

var guidPattern = regexp.MustCompile(`(?i)[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}`)

// findGUID returns the first GUID in s in upper case.
func findGUID(s string) string { return strings.ToUpper(guidPattern.FindString(s)) }

// Inventory is the data of one host.
type Inventory struct {
	HostName string
	VMs      []model.VM
	Parts    []model.Part
}

// Collect reads the inventory. It fails only when the list of machines cannot
// be read. Other failures are recorded in Parts and leave fields unknown.
func Collect(ctx context.Context, q Querier) (Inventory, error) {
	var inv Inventory

	// Hyper-V answers an account without rights with an empty list and no
	// error. The management service is always visible with rights, so its
	// absence tells "no rights" from "no machines".
	service, err := q.Query(ctx, namespace, queryRights)
	if err != nil {
		return inv, fmt.Errorf("check rights: %w", err)
	}
	if len(service) == 0 {
		return inv, ErrNoRights
	}

	machines, err := q.Query(ctx, namespace, queryMachines)
	if err != nil {
		return inv, fmt.Errorf("list machines: %w", err)
	}
	index := map[string]int{}
	for _, row := range machines {
		name, _ := row.String("Name")
		display, _ := row.String("ElementName")
		id := findGUID(name)
		// The host is listed next to its guests, with a computer name in
		// place of the GUID. Caption is no help, it depends on the language.
		if id == "" || len(id) != len(name) {
			inv.HostName = wmi.CleanText(name)
			continue
		}
		index[id] = len(inv.VMs)
		inv.VMs = append(inv.VMs, model.VM{
			ID:              id,
			Name:            wmi.CleanText(display),
			State:           enumName(row, "EnabledState", stateNames),
			ReplicationMode: enumName(row, "ReplicationMode", replicationNames),
		})
	}
	inv.Parts = append(inv.Parts, model.Part{Name: "machines", Status: model.PartOK})

	for _, p := range []struct {
		name, wql, key string
		apply          func(*model.VM, wmi.Object) error
	}{
		{"settings", querySettings, "VirtualSystemIdentifier", applySettings},
		{"security", querySecurity, "InstanceID", applySecurity},
		{"shielding", queryShielding, "SystemName", applyShielding},
		{"guests", queryGuests, "SystemName", applyGuest},
	} {
		inv.Parts = append(inv.Parts, inv.collectPart(ctx, q, index, p.name, p.wql, p.key, p.apply))
	}
	return inv, nil
}

func (inv *Inventory) collectPart(ctx context.Context, q Querier, index map[string]int,
	name, wql, key string, apply func(*model.VM, wmi.Object) error,
) model.Part {
	rows, err := q.Query(ctx, namespace, wql)
	if errors.Is(err, wmi.ErrClassNotFound) {
		return model.Part{Name: name, Status: model.PartUnsupported, Error: err.Error()}
	}
	if err != nil {
		return model.Part{Name: name, Status: model.PartFailed, Error: err.Error()}
	}
	var failed error
	for _, row := range rows {
		id, _ := row.String(key)
		// Rows of checkpoints and of the host match no machine.
		i, ok := index[findGUID(id)]
		if !ok {
			continue
		}
		if err := apply(&inv.VMs[i], row); err != nil && failed == nil {
			failed = fmt.Errorf("machine %s: %w", inv.VMs[i].ID, err)
		}
	}
	if failed != nil {
		return model.Part{Name: name, Status: model.PartFailed, Error: failed.Error()}
	}
	return model.Part{Name: name, Status: model.PartOK}
}

func applySettings(vm *model.VM, row wmi.Object) error {
	// The subtype looks like "Microsoft:Hyper-V:SubType:2".
	if subtype, ok := row.String("VirtualSystemSubType"); ok {
		if n, err := strconv.Atoi(subtype[strings.LastIndex(subtype, ":")+1:]); err == nil {
			vm.Generation = &n
		}
	}
	if version, ok := row.String("Version"); ok {
		vm.ConfigVersion = wmi.CleanText(version)
	}
	vm.SecureBootEnabled = boolProperty(row, "SecureBootEnabled")
	return nil
}

func applySecurity(vm *model.VM, row wmi.Object) error {
	vm.VTPMEnabled = boolProperty(row, "TpmEnabled")
	vm.ShieldingRequested = boolProperty(row, "ShieldingRequested")
	return nil
}

func applyShielding(vm *model.VM, row wmi.Object) error {
	vm.Shielded = boolProperty(row, "Shielded")
	return nil
}

func applyGuest(vm *model.VM, row wmi.Object) error {
	items, _ := row.Strings("GuestIntrinsicExchangeItems")
	guest, err := parseGuest(items)
	vm.Guest = guest
	return err
}

func boolProperty(row wmi.Object, name string) *bool {
	if v, ok := row.Bool(name); ok {
		return &v
	}
	return nil
}

// Values of Msvm_ComputerSystem.EnabledState:
// https://learn.microsoft.com/en-us/windows/win32/hyperv_v2/msvm-computersystem
var stateNames = map[int64]string{
	2:  "running",
	3:  "off",
	4:  "stopping",
	6:  "saved",
	9:  "paused",
	10: "starting",
}

var replicationNames = map[int64]string{
	0: "none",
	1: "primary",
	2: "replica",
	3: "test_replica",
	4: "extended_replica",
}

func enumName(row wmi.Object, property string, names map[int64]string) string {
	v, ok := row.Int(property)
	if !ok {
		return ""
	}
	if name, ok := names[v]; ok {
		return name
	}
	return fmt.Sprintf("other_%d", v)
}
