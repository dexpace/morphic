// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapicases

import "github.com/dexpace/morphic/internal/harness"

// Baseline returns what case oracle oracle is known to find at the core cases,
// the lines the core tests hold their run to.
func Baseline(oracle harness.Oracle) (harness.FindingsBaseline, error) {
	core, _, err := baselines(oracle)
	if err != nil {
		return nil, err
	}
	return harness.ReadFindingsBaseline([]byte(core))
}

// Reasons maps each reason a baseline's line may give to the issue saying why
// its finding is baselined, which the tests holding each baseline check it by.
func Reasons() map[string]string {
	return map[string]string{
		"split-degraded-reports": "#2072: unread keywords split across the outer schema and an allOf entry " +
			"draw two openapi/degraded-construct reports, where written together they draw one",
		"entry-value-set": "#2463: an enum or const split from its rest's type or sibling keywords across " +
			"allOf entries keeps or reports unread keywords differently from when written flat",
		"entry-competing-value-set": "#2118: a const and enum, or a union and enum over a union target, " +
			"placed apart across allOf entries drops or keeps the passed-over keyword differently",
		"custom-vocabulary": "#2376: a schema naming a custom meta-schema is read with every vocabulary its " +
			"OpenAPI version's dialect holds, so a keyword of one the meta-schema leaves out still asserts",
	}
}
