// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// kernelPackage is the last element of a kernel package's path: one the layer
// table of docs/emitters/packages.md places in tier 0, 1 or 2. A kernel
// package reports its codes under emitters/<package>/, and one reporting none
// yet may start, so a target keyed by its name would share that namespace: no
// key's first segment names one
// (docs/emitters/contract/registry.md#the-registry).
type kernelPackage string

// The kernel packages, in the layer table's order.
const (
	kernelPathfold         kernelPackage = "pathfold"
	kernelPathfmt          kernelPackage = "pathfmt"
	kernelJSONError        kernelPackage = "jsonerror"
	kernelSymbolKey        kernelPackage = "symbolkey"
	kernelOptions          kernelPackage = "options"
	kernelPlan             kernelPackage = "plan"
	kernelNaming           kernelPackage = "naming"
	kernelTypemap          kernelPackage = "typemap"
	kernelRuntimePolicy    kernelPackage = "runtimepolicy"
	kernelHints            kernelPackage = "hints"
	kernelVendorExtensions kernelPackage = "vendorextensions"
	kernelRefine           kernelPackage = "refine"
	kernelLayout           kernelPackage = "layout"
	kernelDocRefs          kernelPackage = "docrefs"
	kernelManifest         kernelPackage = "manifest"
	kernelSurface          kernelPackage = "surface"
)

// Validate returns nil for a key meeting the one rule every target key meets,
// and otherwise an error naming the rule it breaks. A key is one or more
// segments joined by "/", each of lowercase ASCII letters, digits and "-" and
// beginning with a letter or a digit, and its first segment names no kernel
// package, one of tiers 0 to 2 in docs/emitters/packages.md
// (docs/emitters/contract/registry.md#the-registry). The error wraps no
// sentinel, since no caller branches on it: the registry reports it as a
// target's breach, and the project as the user's mistake.
func (key TargetKey) Validate() error {
	for segment := range strings.SplitSeq(string(key), "/") {
		if err := checkSegment(segment); err != nil {
			return err
		}
	}
	first, _, _ := strings.Cut(string(key), "/")
	if reserved(first) {
		return fmt.Errorf("first segment %s names the kernel package of that name", quoteBounded(first))
	}
	return nil
}

// checkSegment returns nil for a segment that is non-empty, made of "a" to
// "z", "0" to "9" and "-", and begins with a letter or a digit, and otherwise
// an error naming the rule it breaks. An empty segment cannot be told from a
// separator, and a command line reads a word beginning with "-" as a flag.
func checkSegment(segment string) error {
	if segment == "" {
		return errors.New(`segment "" is empty`)
	}
	for index, character := range segment {
		if ('a' <= character && character <= 'z') || ('0' <= character && character <= '9') || character == '-' {
			continue
		}
		_, width := utf8.DecodeRuneInString(segment[index:])
		return fmt.Errorf("segment %s holds %s, which is no lowercase ASCII letter, digit or \"-\"",
			quoteBounded(segment), quoteBounded(segment[index:index+width]))
	}
	if segment[0] == '-' {
		return fmt.Errorf("segment %s begins with \"-\", not a letter or a digit", quoteBounded(segment))
	}
	return nil
}

// reserved reports whether segment names a kernel package, which a key's
// first segment may not.
func reserved(segment string) bool {
	switch kernelPackage(segment) {
	case kernelPathfold, kernelPathfmt, kernelJSONError, kernelSymbolKey, kernelOptions, kernelPlan, kernelNaming,
		kernelTypemap, kernelRuntimePolicy, kernelHints, kernelVendorExtensions, kernelRefine, kernelLayout, kernelDocRefs,
		kernelManifest, kernelSurface:
		return true
	default:
		return false
	}
}
