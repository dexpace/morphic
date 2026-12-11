// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import "strconv"

// Admission is a reader's answer to whether a type admits a value: yes or no
// where the facts it read decide, and unknown where a fact it could not read
// might (docs/ir/values.md#admission-answers). Its zero value is AdmitsUnknown.
type Admission uint8

const (
	// AdmitsUnknown is the zero default: the answer where a fact the reader did
	// not read might decide.
	AdmitsUnknown Admission = iota
	// AdmitsYes is the answer where every fact the reader read about the type
	// admits the value, and none is left unread.
	AdmitsYes
	// AdmitsNo is the answer where a fact the reader read refuses the value.
	AdmitsNo
)

// AdmissionOf is a judged answer: yes where holds, no otherwise.
func AdmissionOf(holds bool) Admission {
	if holds {
		return AdmitsYes
	}
	return AdmitsNo
}

// String names the answer: yes, no or unknown, and admission(n) for a value
// n no constant names.
func (admission Admission) String() string {
	switch admission {
	case AdmitsYes:
		return "yes"
	case AdmitsNo:
		return "no"
	case AdmitsUnknown:
		return "unknown"
	default:
		return "admission(" + strconv.Itoa(int(admission)) + ")"
	}
}
