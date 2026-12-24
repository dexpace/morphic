// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options

// Encoding is a configuration encoded for the upgrade report.
type Encoding = typedEncoding

// Encode is encode, the report's encoding of a configuration, so a test counts
// what comes after it apart from the codec, whose pooled buffers cost what the
// race detector makes of them.
var Encode = encode

// ReportBetween is reportBetween, comparing two pre-encoded configurations and
// writing their upgrade report findings apart from the codec.
var ReportBetween = reportBetween
