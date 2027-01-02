// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package engine

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/dexpace/morphic/engine/docloader"
	"github.com/dexpace/morphic/engine/project"
	"github.com/dexpace/morphic/ir"
)

// ReadProject reads the project configuration at path, a regular file and
// never a URL, as ReadTriage reads a triage file: no further than 16 MiB, and
// decoded by project.Decode against the directory holding it, placed as a
// spec is (docloader.ResolveFileLocation): absolute, that directory's symlinks
// resolved, and a project that is a symlink read beside the symlink. It
// returns the project config and its upgrade report, which a run takes as
// RunOptions.ProjectDiagnostics. A file it cannot read, one past the bound and
// one Decode refuses are each an error naming path.
func ReadProject(ctx context.Context, path string) (project.Config, []ir.Diagnostic, error) {
	return readProject(ctx, path, docloader.ResolveFileLocation)
}

// readProject is ReadProject with the locating of a path handed in, so a test
// can fail it, which no system reliably does.
func readProject(ctx context.Context, path string, locate func(string) (string, error)) (project.Config, []ir.Diagnostic, error) {
	location, err := locate(path)
	if err != nil {
		return project.Config{}, nil, fmt.Errorf("engine: locate project file %q: %w", path, err)
	}
	if location == "" {
		return project.Config{}, nil, fmt.Errorf("engine: project file %q is no file path", path)
	}
	data, err := readConfigurationFile(ctx, "project file", path)
	if err != nil {
		return project.Config{}, nil, err
	}
	decoded, report, err := project.Decode(data, filepath.Dir(location))
	if err != nil {
		return project.Config{}, nil, fmt.Errorf("engine: project file %q: %w", path, err)
	}
	return decoded, report, nil
}
