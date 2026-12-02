// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package rfc3339

import (
	"strings"
	"time"
)

// Form names a text [Parses] reads: an RFC 3339 §5.6 partial-time, or a
// full-date, T and partial-time, each with or without the time-offset after
// it.
type Form uint8

// The texts [Parses] reads.
const (
	// PartialTime is a time of day with no offset, the partial-time
	// production.
	PartialTime Form = iota
	// FullTime is a time of day with its offset, the full-time production.
	FullTime
	// LocalDateTime is a full-date, T and a partial-time: a date-time with no
	// offset, which RFC 3339 names no production for.
	LocalDateTime
	// DateTime is a date-time with its offset, the date-time production.
	DateTime
)

// Parses reports whether text is the text form names: the grammar's shape
// first, since time.Parse accepts a comma fraction and an offset hour above
// 23, then time.Parse for the calendar and range. The T separator and the Z
// offset may be lower case, which time.Parse refuses, so both are upper-cased
// once the shape is known. A second of 60 is a leap second, which time.Parse
// refuses, so it is parsed as 59. With an offset it is admitted where the time
// in UTC is 23:59 (§5.7). Without one, an offset could put 23:59 at any
// minute, so it is admitted at each.
func Parses(text string, form Form) bool {
	s := text
	layout, clock := "15:04:05", s
	if form == LocalDateTime || form == DateTime {
		if len(s) < len("2006-01-02T") || s[10] != 'T' && s[10] != 't' {
			return false
		}
		layout, clock = "2006-01-02T15:04:05", s[11:]
		s = s[:10] + "T" + clock
	}
	offset := form == FullTime || form == DateTime
	if !clockShape(clock, offset) {
		return false
	}
	if offset {
		layout += "Z07:00"
		if last := len(s) - 1; s[last] == 'z' {
			s = s[:last] + "Z"
		}
	}
	sec := len(s) - len(clock) + len("15:04:")
	leap := s[sec:sec+2] == "60"
	if leap {
		s = s[:sec] + "59" + s[sec+2:]
	}
	t, err := time.Parse(layout, s)
	return err == nil && (!leap || !offset || t.UTC().Hour() == 23 && t.UTC().Minute() == 59)
}

// clockShape reports whether s is hh:mm:ss and an optional fraction of a dot
// and at least one digit, then an offset where offset is set and nothing where
// it is not.
func clockShape(s string, offset bool) bool {
	const clockLength = len("15:04:05")
	if len(s) < clockLength || s[2] != ':' || s[5] != ':' {
		return false
	}
	for _, i := range []int{0, 1, 3, 4, 6, 7} {
		if !isDigit(s[i]) {
			return false
		}
	}
	rest := s[clockLength:]
	if strings.HasPrefix(rest, ".") {
		end := 1
		for end < len(rest) && isDigit(rest[end]) {
			end++
		}
		if end == 1 {
			return false
		}
		rest = rest[end:]
	}
	if offset {
		return isOffset(rest)
	}
	return rest == ""
}

// isOffset reports whether s is Z, z or ±hh:mm with hh 00-23 and mm 00-59.
func isOffset(s string) bool {
	if s == "Z" || s == "z" {
		return true
	}
	if len(s) != len("+05:30") || s[0] != '+' && s[0] != '-' || s[3] != ':' {
		return false
	}
	hour, hourRead := twoDigits(s[1:3])
	minute, minuteRead := twoDigits(s[4:6])
	return hourRead && minuteRead && hour <= 23 && minute <= 59
}

// twoDigits reads s, two bytes, as a number, and false when either is not a
// digit.
func twoDigits(s string) (int, bool) {
	if !isDigit(s[0]) || !isDigit(s[1]) {
		return 0, false
	}
	return int(s[0]-'0')*10 + int(s[1]-'0'), true
}

// isDigit reports whether c is an ASCII decimal digit.
func isDigit(c byte) bool { return c >= '0' && c <= '9' }
