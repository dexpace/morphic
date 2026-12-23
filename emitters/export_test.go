// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters

// BoundParts returns the key and the configuration bound holds, so a test
// reads a Bound, which production code reads only by generating with it.
func BoundParts(bound Bound) (TargetKey, Configuration) {
	return bound.key, bound.configuration
}

// QuoteBounded is quoteBounded, so a test holds the one bound every quote in
// the package but a path's takes.
func QuoteBounded(text string) string {
	return quoteBounded(text)
}

// CheckPaths is checkPaths, the path duties Generate runs, so a test counts
// what they hand the fold.
func CheckPaths(artifacts []Artifact, fold func(string) string) error {
	return checkPaths(artifacts, fold)
}

// MaxErrorsWrapped is the bound on the errors a target's own error wraps.
const MaxErrorsWrapped = maxErrorsWrapped
