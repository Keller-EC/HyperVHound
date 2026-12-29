package hyperv

import (
	"encoding/xml"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Keller-EC/HyperVHound/internal/model"
)

const (
	maxGuestItem = 64 << 10
	// A DNS name has at most 253 characters, the OS names are shorter.
	maxText = 256
)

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
			guest.FQDN = strings.TrimSuffix(cleanText(data), ".")
		case "OSName":
			guest.OSName = cleanText(data)
		case "OSVersion":
			guest.OSVersion = cleanText(data)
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

// cleanText removes characters that could break a terminal or hide part of a
// name. A value that is too long is dropped: a cut name could match another
// computer.
func cleanText(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == utf8.RuneError || !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s))
	if utf8.RuneCountInString(s) > maxText {
		return ""
	}
	return s
}
