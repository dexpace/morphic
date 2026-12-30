// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package rfc3339

import (
	"strings"
	"time"
)

// Format is one of the texts [Valid] reads. Its zero value is none of them.
type Format uint8

const (
	// PartialTime is a time of day with no offset, the partial-time
	// production.
	PartialTime Format = iota + 1
	// FullTime is a time of day with its offset, the full-time production.
	FullTime
	// LocalDateTime is a full-date, T and a partial-time: a date-time with no
	// offset, which RFC 3339 names no production for.
	LocalDateTime
	// DateTime is a date-time with its offset, the date-time production.
	DateTime
)

// Valid reports whether text is written in format: the grammar's shape
// first, since time.Parse accepts a comma fraction and an offset hour above
// 23, then time.Parse for the calendar and range. The T separator and the Z
// offset may be lower case, which time.Parse refuses, so both are upper-cased
// once the shape is known. A second of 60 is a leap second, which time.Parse
// refuses, so it is parsed as 59. With an offset it is admitted where the time
// in UTC is 23:59 (§5.7). Without one, an offset could put 23:59 at any
// minute, so it is admitted at each.
func Valid(text string, format Format) bool {
	var withDate, offset bool
	switch format {
	case PartialTime:
	case FullTime:
		offset = true
	case LocalDateTime:
		withDate = true
	case DateTime:
		withDate, offset = true, true
	default:
		return false
	}
	layout, clock := "15:04:05", text
	if withDate {
		if len(text) < len("2006-01-02T") || text[10] != 'T' && text[10] != 't' {
			return false
		}
		layout, clock = "2006-01-02T15:04:05", text[11:]
		text = text[:10] + "T" + clock
	}
	if !clockShape(clock, offset) {
		return false
	}
	if offset {
		layout += "Z07:00"
		if last := len(text) - 1; text[last] == 'z' {
			text = text[:last] + "Z"
		}
	}
	sec := len(text) - len(clock) + len("15:04:")
	leap := text[sec:sec+2] == "60"
	if leap {
		text = text[:sec] + "59" + text[sec+2:]
	}
	parsed, err := time.Parse(layout, text)
	return err == nil && (!leap || !offset || parsed.UTC().Hour() == 23 && parsed.UTC().Minute() == 59)
}

// clockShape reports whether text is hh:mm:ss and an optional fraction of a dot
// and at least one digit, then an offset where offset is set and nothing where
// it is not.
func clockShape(text string, offset bool) bool {
	const clockLength = len("15:04:05")
	if len(text) < clockLength || text[2] != ':' || text[5] != ':' {
		return false
	}
	for _, i := range []int{0, 1, 3, 4, 6, 7} {
		if !isDigit(text[i]) {
			return false
		}
	}
	rest := text[clockLength:]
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

// isOffset reports whether text is Z, z or ±hh:mm with hh 00-23 and mm 00-59.
func isOffset(text string) bool {
	if text == "Z" || text == "z" {
		return true
	}
	if len(text) != len("+05:30") || text[0] != '+' && text[0] != '-' || text[3] != ':' {
		return false
	}
	hour, hourRead := twoDigits(text[1:3])
	minute, minuteRead := twoDigits(text[4:6])
	return hourRead && minuteRead && hour <= 23 && minute <= 59
}

// twoDigits reads text, two bytes, as a number, and false when either is not a
// digit.
func twoDigits(text string) (int, bool) {
	if !isDigit(text[0]) || !isDigit(text[1]) {
		return 0, false
	}
	return int(text[0]-'0')*10 + int(text[1]-'0'), true
}

// isDigit reports whether character is an ASCII decimal digit.
func isDigit(character byte) bool { return character >= '0' && character <= '9' }
