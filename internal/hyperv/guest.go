package hyperv

import (
	"encoding/xml"
	"fmt"
	"strings"

	"github.com/Keller-EC/HyperVHound/internal/model"
	"github.com/Keller-EC/HyperVHound/internal/wmi"
)

const maxGuestItem = 64 << 10

type guestItem struct {
	Properties []struct {
		Name  string `xml:"NAME,attr"`
		Value string `xml:"VALUE"`
	} `xml:"PROPERTY"`
}

// parseGuest reads GuestIntrinsicExchangeItems. Each item is an embedded
// Msvm_KvpExchangeDataItem in XML with a "Name" and a "Data" property. It
// returns nil when the guest reported nothing useful.
func parseGuest(items []string) (*model.Guest, error) {
	var guest model.Guest
	var firstErr error
	for _, raw := range items {
		name, data, err := parseGuestItem(raw)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		switch name {
		case "FullyQualifiedDomainName":
			guest.FQDN = strings.TrimSuffix(wmi.CleanText(data), ".")
		case "OSName":
			guest.OSName = wmi.CleanText(data)
		case "OSVersion":
			guest.OSVersion = wmi.CleanText(data)
		}
	}
	if guest == (model.Guest{}) {
		return nil, firstErr
	}
	return &guest, firstErr
}

func parseGuestItem(raw string) (name, data string, err error) {
	if len(raw) > maxGuestItem {
		return "", "", fmt.Errorf("guest item is too long: %d bytes", len(raw))
	}
	var item guestItem
	if err := xml.Unmarshal([]byte(raw), &item); err != nil {
		return "", "", fmt.Errorf("parse guest item: %w", err)
	}
	for _, p := range item.Properties {
		switch p.Name {
		case "Name":
			name = p.Value
		case "Data":
			data = p.Value
		}
	}
	return name, data, nil
}
