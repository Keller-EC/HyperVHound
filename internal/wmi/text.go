package wmi

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxText is the length limit of CleanText. A DNS name has at most 253
// characters, names of systems and accounts are shorter.
const MaxText = 256

// MaxNote is the length limit of CleanNote.
const MaxNote = 4096

// CleanText removes characters that could break a terminal or hide part of a
// name. A value that is too long is dropped: a cut name could match another
// computer.
func CleanText(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == utf8.RuneError || !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s))
	if utf8.RuneCountInString(s) > MaxText {
		return ""
	}
	return s
}

// CleanNote is CleanText for free text. It keeps line breaks, and it cuts a
// value that is too long: nothing is looked up by a note.
func CleanNote(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case r == '\r':
			return '\n'
		case r == '\t':
			return ' '
		case r == utf8.RuneError || !unicode.IsPrint(r):
			return -1
		}
		return r
	}, s))
	if runes := []rune(s); len(runes) > MaxNote {
		return string(runes[:MaxNote]) + " [cut]"
	}
	return s
}
