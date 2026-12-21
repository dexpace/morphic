// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package engine

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/dexpace/morphic/engine/project"
	"github.com/dexpace/morphic/engine/reader"
	"github.com/dexpace/morphic/ir"
)

// maxProjectBytes bounds a project file ReadProject reads, 16 MiB, as a
// triage file is bounded: a target takes a few hundred bytes of it.
const maxProjectBytes = 16 << 20

// ReadProject reads the project configuration at path, a regular file and
// never a URL, as ReadTriage reads a triage file: no further than 16 MiB, and
// decoded by project.Decode against the directory holding it, placed as a
// spec is (reader.SpecLocation): absolute, that directory's links resolved,
// and a project that is a link read beside the link. It returns the project
// and its upgrade report, which a run takes as RunOptions.ProjectFindings. A
// file it cannot read, one past the bound and one Decode refuses are each an
// error naming path.
func ReadProject(ctx context.Context, path string) (project.Project, []ir.Diagnostic, error) {
	return readProject(ctx, path, reader.SpecLocation)
}

// readProject is ReadProject with the locating of a path handed in, so a test
// can fail it, which no system reliably does.
func readProject(ctx context.Context, path string, locate func(string) (string, error)) (project.Project, []ir.Diagnostic, error) {
	location, err := locate(path)
	if err != nil {
		return project.Project{}, nil, fmt.Errorf("engine: locate project file %q: %w", path, err)
	}
	if location == "" {
		return project.Project{}, nil, fmt.Errorf("engine: project file %q is no file path", path)
	}
	data, err := reader.ReadSource(ctx, location, maxProjectBytes)
	if err != nil {
		return project.Project{}, nil, fmt.Errorf("engine: read project file %q: %w", path, err)
	}
	if len(data) > maxProjectBytes {
		return project.Project{}, nil, fmt.Errorf("engine: project file %q holds more than %d bytes", path, maxProjectBytes)
	}
	decoded, report, err := project.Decode(data, filepath.Dir(location))
	if err != nil {
		// The error quotes an unknown member's name whole, as json reports it,
		// bounded by the file's size alone (#2622).
		return project.Project{}, nil, fmt.Errorf("engine: project file %q: %w", path, err)
	}
	return decoded, report, nil
}
