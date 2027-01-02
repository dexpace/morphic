// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irfacts_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
	"github.com/dexpace/morphic/ir/irtest"
)

// nestedGroupsDoc returns a document with one operation, nested depth groups
// down in a service's groups.
func nestedGroupsDoc(depth int) *ir.Document {
	operationGroup := ir.OperationGroup{ID: "operation-group/x/leaf", Operations: []ir.Operation{{ID: "operation/x/o"}}}
	for i := range depth {
		operationGroup = ir.OperationGroup{ID: ir.GroupID(fmt.Sprintf("operation-group/x/n%d", i)), Groups: []ir.OperationGroup{operationGroup}}
	}
	doc := irtest.DocOf(irtest.ModelOf("type/x/M", nil))
	doc.Services = []ir.Service{{ID: "service/x", Groups: []ir.OperationGroup{operationGroup}}}
	return doc
}

// TestIndex_OperationsTruncatedSaysTheFactsReadPartOfTheDocument holds the index
// to telling a caller when what it derives from operations, Usage,
// CorrelationKey and OwnerPath, answers for part of the document: operations
// nested past the groups' depth bound are not read.
func TestIndex_OperationsTruncatedSaysTheFactsReadPartOfTheDocument(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		depth int
		want  bool
	}{
		{"130 groups nested one in another", 130, true},
		{"3 groups", 3, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, irfacts.New(nestedGroupsDoc(tc.depth)).OperationsTruncated(), "asked first")

			facts := irfacts.New(nestedGroupsDoc(tc.depth))
			facts.Usage("type/x/M")
			facts.CorrelationKey("operation/x/o")
			facts.OwnerPath("type/x/M")
			assert.Equal(t, tc.want, facts.OperationsTruncated(), "asked after the facts that read operations")
		})
	}
}
