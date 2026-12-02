// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package rfc3339 reads the time and date-time texts of RFC 3339 §5.6 by
// their grammar, which time.Parse alone does not hold to. It knows no morphic
// concept and imports only the standard library, so ir and the packages above
// it share one reading of each production.
package rfc3339
