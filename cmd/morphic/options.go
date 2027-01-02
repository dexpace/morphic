// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/ir"
)

// flagValue is a flag's value as pflag reads and documents it.
type flagValue struct {
	// typeName names the value in flag documentation.
	typeName string
	// render writes the value as typed, which help shows as the flag's default,
	// "" being none.
	render func() string
	// set records the text a user gives, or refuses it and records nothing.
	set func(raw string) error
}

func (f flagValue) String() string       { return f.render() }
func (f flagValue) Type() string         { return f.typeName }
func (f flagValue) Set(raw string) error { return f.set(raw) }

// parsed is the value of a flag held at value, its default until the flag is
// given. It is parsed as it is set, so text parse refuses is a misuse reported
// while the flags are read, and the run is handed a value already checked
// rather than the text it came from.
func parsed[T any](value *T, typeName string, parse func(raw string) (T, error)) flagValue {
	return flagValue{
		typeName: typeName,
		render:   func() string { return fmt.Sprint(*value) },
		set: func(raw string) error {
			read, err := parse(raw)
			if err != nil {
				return err
			}
			*value = read
			return nil
		},
	}
}

// verbatim parses a flag's text as itself, refusing none.
func verbatim[T ~string](raw string) (T, error) { return T(raw), nil }

// repeated is the value of a repeatable flag, collected at values verbatim and
// in order. Which values exist, and what a repeated or empty one means, is the
// engine's to say: checking them here as well would keep a second copy of a
// list the CLI cannot see change.
func repeated(values *[]string, typeName string) flagValue {
	return flagValue{
		typeName: typeName,
		render:   func() string { return strings.Join(*values, " ") },
		set: func(raw string) error {
			*values = append(*values, raw)
			return nil
		},
	}
}

// compilerSettings collects the repeated `--compiler-option key=value` settings
// that configure whichever compiler the spec turns out to need.
//
// It carries the pairs verbatim rather than parsing them, because the CLI does
// not know which compiler will read them: the names, the accepted values and
// what counts as a file path are the compiler's own, and a CLI that validated
// any of them would be holding a second copy of a vocabulary it cannot see
// change. What is checked here is the shape every compiler's settings share —
// that a pair has both halves, and that no key was given twice.
type compilerSettings map[string]string

// set records one key=value pair. A repeated key is refused rather than
// overwritten: one of the two values would take effect with nothing to say
// which, and a user who typed both meant something by each.
func (s compilerSettings) set(raw string) error {
	key, value, ok := strings.Cut(raw, "=")
	if !ok {
		return fmt.Errorf("invalid compiler option %q: expected key=value", raw)
	}
	if key == "" {
		return fmt.Errorf("empty option name in %q", raw)
	}
	if _, given := s[key]; given {
		return fmt.Errorf("option %q set more than once", key)
	}
	s[key] = value
	return nil
}

// diagnosticsFormat is how the findings are written to stderr.
type diagnosticsFormat string

// The formats --diagnostics-format takes: text for a person, json for a
// program.
const (
	formatText diagnosticsFormat = "text"
	formatJSON diagnosticsFormat = "json"
)

// parseFormat reads the format raw names, refusing one there is no writer for.
func parseFormat(raw string) (diagnosticsFormat, error) {
	switch format := diagnosticsFormat(raw); format {
	case formatText, formatJSON:
		return format, nil
	default:
		return "", fmt.Errorf("%q is no diagnostics format (known: %s, %s)", raw, formatText, formatJSON)
	}
}

// parseSeverity reads the severity raw names, refusing one the IR does not
// declare.
func parseSeverity(raw string) (ir.Severity, error) {
	if !ir.Severity(raw).Valid() {
		return "", fmt.Errorf("invalid severity %q (known: %s)", raw, strings.Join(ir.SeverityNames(), ", "))
	}
	return ir.Severity(raw), nil
}

// parseCount reads the count raw spells, refusing one that is not a whole
// number of 0 or more.
func parseCount(raw string) (int, error) {
	count, err := strconv.Atoi(raw)
	if err != nil || count < 0 {
		return 0, fmt.Errorf("want a count of 0 or more, got %q", raw)
	}
	return count, nil
}
