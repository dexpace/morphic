// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package rfc3339_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/rfc3339"
)

// TestValid_ReadsEachFormat pins the four texts of RFC 3339 §5.6 Valid reads:
// a partial-time and a local date-time carry no offset, a full-time and a
// date-time carry one, and each refuses what the other spelling of its clock
// writes. A second of 60 is a leap second, admitted with an offset only where
// the time in UTC is 23:59 (§5.7).
func TestValid_ReadsEachFormat(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		text   string
		format rfc3339.Format
		want   bool
	}{
		{"a partial-time", "23:59:59", rfc3339.PartialTime, true},
		{"a partial-time with a fraction", "23:59:59.5", rfc3339.PartialTime, true},
		{"a partial-time with an offset", "23:59:59Z", rfc3339.PartialTime, false},
		{"a partial-time leap second at any minute", "12:34:60", rfc3339.PartialTime, true},
		{"a partial-time with a comma fraction", "23:59:59,5", rfc3339.PartialTime, false},
		{"a partial-time at hour 24", "24:00:00", rfc3339.PartialTime, false},
		{"a partial-time with a letter for a digit", "23:5a:59", rfc3339.PartialTime, false},
		{"a partial-time with a dot and no fraction", "23:59:59.", rfc3339.PartialTime, false},
		{"a full-time with a Z offset", "23:59:59Z", rfc3339.FullTime, true},
		{"a full-time with a lower case z", "23:59:59z", rfc3339.FullTime, true},
		{"a full-time with the widest offset", "23:59:59-23:59", rfc3339.FullTime, true},
		{"a full-time with no offset", "23:59:59", rfc3339.FullTime, false},
		{"a full-time offset with no colon", "23:59:59+0500", rfc3339.FullTime, false},
		{"a full-time offset hour of 24", "23:59:59+24:00", rfc3339.FullTime, false},
		{"a full-time offset with a letter", "23:59:59+0a:30", rfc3339.FullTime, false},
		{"a full-time leap second behind UTC", "15:59:60-08:00", rfc3339.FullTime, true},
		{"a full-time leap second at the wrong minute", "23:58:60Z", rfc3339.FullTime, false},
		{"a local date-time", "2024-02-29T23:59:59", rfc3339.LocalDateTime, true},
		{"a local date-time with a lower case t", "2024-02-29t23:59:59", rfc3339.LocalDateTime, true},
		{"a local date-time with an offset", "2024-02-29T23:59:59Z", rfc3339.LocalDateTime, false},
		{"a local date-time off the calendar", "2023-02-29T00:00:00", rfc3339.LocalDateTime, false},
		{"a local date-time with a space", "2024-01-01 00:00:00", rfc3339.LocalDateTime, false},
		{"a date-time", "2024-01-01T00:00:00.5Z", rfc3339.DateTime, true},
		{"a date-time in lower case", "2024-01-01t00:00:00z", rfc3339.DateTime, true},
		{"a date-time with no offset", "2024-01-01T00:00:00", rfc3339.DateTime, false},
		{"a date-time leap second", "2016-12-31T23:59:60Z", rfc3339.DateTime, true},
		{"a date-time leap second at the wrong hour", "2016-12-31T22:59:60Z", rfc3339.DateTime, false},
		{"a date-time with a comma fraction", "2024-01-01T00:00:00,5Z", rfc3339.DateTime, false},
		{"a date alone", "2024-01-01", rfc3339.DateTime, false},
		{"an empty text", "", rfc3339.FullTime, false},
		{"the zero format with a partial-time", "23:59:59", rfc3339.Format(0), false},
		{"the zero format with a date-time", "2024-01-01T00:00:00Z", rfc3339.Format(0), false},
		{"an unknown format with a partial-time", "23:59:59", rfc3339.Format(99), false},
		{"an unknown format with a date-time", "2024-01-01T00:00:00Z", rfc3339.Format(99), false},
	} {
		assert.Equal(t, tc.want, rfc3339.Valid(tc.text, tc.format), "%s: %q", tc.name, tc.text)
	}
}
