// Package model describes the collected data. A nil field means that the
// value is unknown, which is not the same as false or empty.
package model

import "time"

// FormatVersion changes when old snapshots can no longer be read.
const FormatVersion = 1

// Snapshot is the raw result of one collection.
type Snapshot struct {
	FormatVersion int       `json:"format_version"`
	ToolVersion   string    `json:"tool_version"`
	CollectedAt   time.Time `json:"collected_at"`
	Host          Host      `json:"host"`
}

// HostStatus tells how the collection from a host ended.
type HostStatus string

// Host statuses.
const (
	StatusOK          HostStatus = "ok"
	StatusPartial     HostStatus = "partial"
	StatusNoRights    HostStatus = "no_rights"
	StatusNotHyperV   HostStatus = "not_hyperv"
	StatusUnreachable HostStatus = "unreachable"
	StatusAuthFailed  HostStatus = "auth_failed"
	StatusTimeout     HostStatus = "timeout"
	StatusError       HostStatus = "error"
)

// Host is a server that was asked for its virtual machines.
//
// ComputerSID and FQDN come from the computer object in Active Directory and
// are empty when the host was not looked up there.
type Host struct {
	Target      string     `json:"target"`
	Name        string     `json:"name,omitempty"`
	FQDN        string     `json:"fqdn,omitempty"`
	ComputerSID string     `json:"computer_sid,omitempty"`
	Status      HostStatus `json:"status"`
	Error       string     `json:"error,omitempty"`
	Parts       []Part     `json:"parts,omitempty"`
	VMs         []VM       `json:"vms,omitempty"`
}

// Collected reports whether the list of machines was read.
func (h Host) Collected() bool {
	return h.Status == StatusOK || h.Status == StatusPartial
}

// PartStatus tells how one query ended.
type PartStatus string

// Part statuses. Unsupported means that this Windows version lacks the class.
const (
	PartOK          PartStatus = "ok"
	PartFailed      PartStatus = "failed"
	PartUnsupported PartStatus = "unsupported"
)

// Part is the result of one query. A failed part leaves its fields unknown
// but does not discard the rest of the host.
type Part struct {
	Name   string     `json:"name"`
	Status PartStatus `json:"status"`
	Error  string     `json:"error,omitempty"`
}

// VM is a virtual machine as its host describes it.
type VM struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	State              string `json:"state,omitempty"`
	ReplicationMode    string `json:"replication_mode,omitempty"`
	Generation         *int   `json:"generation,omitempty"`
	ConfigVersion      string `json:"config_version,omitempty"`
	SecureBootEnabled  *bool  `json:"secure_boot_enabled,omitempty"`
	VTPMEnabled        *bool  `json:"vtpm_enabled,omitempty"`
	ShieldingRequested *bool  `json:"shielding_requested,omitempty"`
	Shielded           *bool  `json:"shielded,omitempty"`
	Guest              *Guest `json:"guest,omitempty"`
}

// Guest is what the operating system inside the VM says about itself. The
// administrator of the guest can fake these values.
type Guest struct {
	FQDN      string `json:"fqdn,omitempty"`
	OSName    string `json:"os_name,omitempty"`
	OSVersion string `json:"os_version,omitempty"`
}
