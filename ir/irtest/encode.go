// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irtest

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/dexpace/morphic/ir"
)

// MarshalJSON returns doc's canonical JSON, which changes when anything doc
// reaches does, and fails the test when doc does not encode.
func MarshalJSON(t *testing.T, doc *ir.Document) string {
	t.Helper()
	return marshalJSON(t, doc)
}

// marshalJSON holds MarshalJSON's logic against the minimal testingT surface,
// so its failure is testable.
func marshalJSON(testingT testingT, doc *ir.Document) string {
	testingT.Helper()
	raw, err := json.Marshal(doc)
	if err != nil {
		testingT.Fatalf("encode the document: %v", err)
		return ""
	}
	return string(raw)
}

// MarshalRejectsCycle reports whether the JSON encoder refuses doc for
// containing itself. The encoder's sentinel is not exported, so its message is
// all there is to read. That serves, since the question is what the encoder
// makes of doc, not what irverify or ir's own walk does.
func MarshalRejectsCycle(doc *ir.Document) bool {
	_, err := json.Marshal(doc)
	return err != nil && strings.Contains(err.Error(), "cycle")
}
