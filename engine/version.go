// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package engine

import "runtime/debug"

// morphicModule is the module whose version names a build of Morphic, whether
// it is the binary's main module or a dependency an embedder builds in.
const morphicModule = "github.com/dexpace/morphic"

// devVersion names a build that carries no version of Morphic's module.
const devVersion = "devel"

// ModuleVersion returns the version of Morphic that info describes, the one
// --version prints and a manifest records: the main module's version where
// Morphic is the main module, else the version of its entry among the
// dependencies, so an embedder's own version never names Morphic. An entry a
// replace directive points elsewhere names the code built in only where it
// points at another version of Morphic's own module. A release tag or a
// commit's pseudo-version, "+dirty" kept; "devel" where none names one: a
// nil info, a local directory or another module's code among them.
func ModuleVersion(info *debug.BuildInfo) string {
	if info == nil {
		return devVersion
	}
	if info.Main.Path == morphicModule {
		return versionOrDevel(info.Main.Version)
	}
	for _, dependency := range info.Deps {
		if dependency != nil && dependency.Path == morphicModule {
			return dependencyVersion(dependency)
		}
	}
	return devVersion
}

// dependencyVersion returns the version of the code a dependency entry built in:
// its replacement's where a replace directive names one, which is Morphic's
// version only where the replacement is Morphic's module at a version.
func dependencyVersion(dependency *debug.Module) string {
	if dependency.Replace == nil {
		return versionOrDevel(dependency.Version)
	}
	if dependency.Replace.Path != morphicModule {
		return devVersion
	}
	return versionOrDevel(dependency.Replace.Version)
}

// versionOrDevel returns version, or devVersion where the toolchain stamped
// none: an empty version, or "(devel)" for a build outside a module's checkout.
func versionOrDevel(version string) string {
	if version == "" || version == "(devel)" {
		return devVersion
	}
	return version
}
