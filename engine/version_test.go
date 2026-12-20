// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package engine_test

import (
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/engine"
)

// morphic is Morphic's module, as a build names it.
const morphic = "github.com/dexpace/morphic"

func TestModuleVersion_NamesMorphicsVersionWhoeverBuiltIt(t *testing.T) {
	t.Parallel()
	embedder := debug.Module{Path: "example.com/embedder", Version: "v9.9.9"}
	for _, tc := range []struct {
		name string
		info *debug.BuildInfo
		want string
	}{
		{"no build info", nil, "devel"},
		{"no module at all", &debug.BuildInfo{}, "devel"},
		{"Morphic built with no version", &debug.BuildInfo{Main: debug.Module{Path: morphic}}, "devel"},
		{"Morphic built outside a checkout",
			&debug.BuildInfo{Main: debug.Module{Path: morphic, Version: "(devel)"}}, "devel"},
		{"a release of Morphic", &debug.BuildInfo{Main: debug.Module{Path: morphic, Version: "v1.2.3"}}, "v1.2.3"},
		{"a checkout of Morphic with changes",
			&debug.BuildInfo{Main: debug.Module{Path: morphic, Version: "v0.0.0-20261009160651-e0c9762651cc+dirty"}},
			"v0.0.0-20261009160651-e0c9762651cc+dirty"},
		{"an embedder building a release of Morphic in", &debug.BuildInfo{Main: embedder, Deps: []*debug.Module{
			{Path: "example.com/other", Version: "v0.1.0"}, nil, {Path: morphic, Version: "v1.4.0"},
		}}, "v1.4.0"},
		{"an embedder replacing Morphic with a local directory", &debug.BuildInfo{Main: embedder, Deps: []*debug.Module{
			{Path: morphic, Version: "v1.4.0", Replace: &debug.Module{Path: "/src/morphic", Version: "(devel)"}},
		}}, "devel"},
		{"an embedder replacing Morphic with a fork", &debug.BuildInfo{Main: embedder, Deps: []*debug.Module{
			{Path: morphic, Version: "v1.4.0", Replace: &debug.Module{Path: "example.com/fork/morphic", Version: "v1.4.0"}},
		}}, "devel"},
		{"an embedder replacing Morphic with another release", &debug.BuildInfo{Main: embedder, Deps: []*debug.Module{
			{Path: morphic, Version: "v1.4.0", Replace: &debug.Module{Path: morphic, Version: "v1.4.1"}},
		}}, "v1.4.1"},
		{"an embedder whose Morphic entry has no version", &debug.BuildInfo{Main: embedder, Deps: []*debug.Module{
			{Path: morphic, Version: "(devel)"},
		}}, "devel"},
		{"an embedder whose dependencies name no Morphic", &debug.BuildInfo{Main: embedder, Deps: []*debug.Module{
			{Path: "example.com/other", Version: "v0.1.0"},
		}}, "devel"},
		{"an embedder with no dependencies", &debug.BuildInfo{Main: embedder}, "devel"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, engine.ModuleVersion(tc.info))
		})
	}
}
