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
	// StatusCanceled is for hosts that were not finished when the user
	// stopped the program. It says nothing about the host.
	StatusCanceled HostStatus = "canceled"
)

// Host is a server that was asked for its virtual machines.
//
// ComputerSID comes from the computer object in Active Directory and is empty
// when the host was not looked up there. FQDN and Domain are empty for a host
// outside a domain.
type Host struct {
	Target      string `json:"target"`
	Name        string `json:"name,omitempty"`
	FQDN        string `json:"fqdn,omitempty"`
	Domain      string `json:"domain,omitempty"`
	ComputerSID string `json:"computer_sid,omitempty"`
	// DomainController is only meaningful when Domain is known.
	DomainController bool       `json:"domain_controller,omitempty"`
	Status           HostStatus `json:"status"`
	Error            string     `json:"error,omitempty"`
	Parts            []Part     `json:"parts,omitempty"`
	VMs              []VM       `json:"vms,omitempty"`
	// HyperVAdmins are the members of the local group S-1-5-32-578. The list
	// is complete only when the part PartAdmins is ok.
	HyperVAdmins []Principal `json:"hyperv_admins,omitempty"`
}

// Principal is a member of a local group. SID is empty when the host only
// told the name of a domain account.
type Principal struct {
	SID string `json:"sid,omitempty"`
	// Name looks like CONTOSO\alice.
	Name string `json:"name,omitempty"`
	// Local accounts exist only on the host and not in Active Directory.
	Local bool `json:"local,omitempty"`
}

// PartOK reports whether the named part was read completely.
func (h Host) PartOK(name string) bool {
	for _, p := range h.Parts {
		if p.Name == name {
			return p.Status == PartOK
		}
	}
	return false
}

// SetPart replaces the part with the same name.
func (h *Host) SetPart(part Part) {
	for i := range h.Parts {
		if h.Parts[i].Name == part.Name {
			h.Parts[i] = part
		}
	}
}

// UpdateStatus sets the status of a collected host from its parts.
func (h *Host) UpdateStatus() {
	if !h.Collected() {
		return
	}
	h.Status = StatusOK
	for _, p := range h.Parts {
		if p.Status == PartFailed {
			h.Status = StatusPartial
		}
	}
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

// PartAdmins is the name of the part with the Hyper-V administrators.
const PartAdmins = "admins"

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
	// Notes is free text of administrators. It is read only on request, an
	// empty value does not mean that the machine has no notes.
	Notes string `json:"notes,omitempty"`
	Guest *Guest `json:"guest,omitempty"`
	// Computer is the account in Active Directory that belongs to the guest.
	Computer *Computer `json:"computer,omitempty"`
}

// IsShielded tells whether the machine is protected from its host. Hyper-V
// reports the actual state only for running machines, for the others the
// configured state has to do. If neither is known the answer is no: shielded
// machines are rare, and a missed path is worse than an extra one.
func (vm VM) IsShielded() bool {
	if vm.Shielded != nil {
		return *vm.Shielded
	}
	return vm.ShieldingRequested != nil && *vm.ShieldingRequested
}

// Computer is a computer account that was found for a machine.
type Computer struct {
	SID  string `json:"sid"`
	Name string `json:"name"`
	// ByGuestName is true if the guest reported the name of this computer,
	// and false if only the name of the machine matches.
	ByGuestName bool `json:"by_guest_name"`
	// GuestRecord is true if the computer registered itself in the directory
	// as a Hyper-V guest.
	GuestRecord bool `json:"guest_record"`
}

// Guest is what the operating system inside the VM says about itself. The
// administrator of the guest can fake these values.
type Guest struct {
	FQDN      string `json:"fqdn,omitempty"`
	OSName    string `json:"os_name,omitempty"`
	OSVersion string `json:"os_version,omitempty"`
}
