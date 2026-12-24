// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options

// Encode is encode, the text the report compares, so a test counts what comes
// after it apart from the encoder, whose pooled buffers cost what the race
// detector makes of them.
var Encode = encode

// ReportBetween is reportBetween, the report of a configuration's text and of two
// texts Encode returned.
var ReportBetween = reportBetween

// PointerTail is pointerTail, all of a pointer the walk hands a member.
var PointerTail = pointerTail
