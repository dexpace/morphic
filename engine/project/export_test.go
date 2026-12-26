// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package project

// ProjectVersions returns how many versions the project's schema holds, so a
// test states the last.
func ProjectVersions() int { return len(projectSchema().Versions) }
