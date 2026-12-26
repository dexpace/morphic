// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package jsonerror is an error of encoding/json/v2 or jsontext worded for
// whoever wrote the JSON it is about. The library's own message is worded for
// whoever wrote the Go: it names the Go type decoded into, quotes an unknown or
// repeated member's name however long, and picks one of two verbs as a process
// starts, so one fault reads differently from run to run. It knows no morphic
// concept, so any package that reports such an error can share it from below.
package jsonerror
