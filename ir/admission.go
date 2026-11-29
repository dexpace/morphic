// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

// Admission is a reader's answer to whether a type admits a value: yes or no
// where the facts it read decide, and unknown where a fact it could not read
// might.
type Admission uint8

const (
	// AdmitsUnknown is the answer where a fact the reader did not read might
	// decide.
	AdmitsUnknown Admission = iota
	// AdmitsYes is the answer where every fact the reader read about the type
	// admits the value, and none is left unread.
	AdmitsYes
	// AdmitsNo is the answer where a fact the reader read refuses the value.
	AdmitsNo
)
