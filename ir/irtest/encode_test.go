// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irtest_test

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// TestMarshalJSON_IsTheDocumentsCanonicalJSON pins that MarshalJSON is the document's
// own encoding, not a rendering of its own.
func TestMarshalJSON_IsTheDocumentsCanonicalJSON(t *testing.T) {
	t.Parallel()
	doc := irtest.DocOf(irtest.ScalarOf("type/x/S", ""))
	doc.IRVersion = ir.IRVersion
	want, err := json.Marshal(doc)
	require.NoError(t, err)
	assert.Equal(t, string(want), irtest.MarshalJSON(t, doc))
}

// TestMarshalJSON_FailsTheTestOnADocumentThatDoesNotEncode drives the failure on
// its own goroutine, since the recorder's Fatalf unwinds the one it runs on.
func TestMarshalJSON_FailsTheTestOnADocumentThatDoesNotEncode(t *testing.T) {
	t.Parallel()
	rec := &recordingT{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		irtest.MarshalJSONOn(rec, badExtDoc())
	}()
	<-done
	assert.True(t, rec.aborted)
	assert.Contains(t, rec.fatalf, "encode the document")
	assert.GreaterOrEqual(t, rec.helperCalls, 1, "encoded marks itself a helper")
}

// TestMarshalRejectsCycle_ReadsOnlyTheCycleRefusal pins both halves: a value that
// contains itself is refused as a cycle, and neither a document that encodes
// nor one refused for another reason is.
func TestMarshalRejectsCycle_ReadsOnlyTheCycleRefusal(t *testing.T) {
	t.Parallel()
	constructor := &ir.ConstructorValue{Scalar: "type/x/S", Name: "from"}
	self := ir.Value{Kind: ir.ValueConstructor, Constructor: constructor}
	constructor.Args = []ir.Value{self}
	cyclic := irtest.DocOf(irtest.ModelOf("type/x/M", func(model *ir.Model) {
		model.Examples = []ir.Example{{Value: &self}}
	}))
	cyclic.IRVersion = ir.IRVersion

	assert.True(t, irtest.MarshalRejectsCycle(cyclic))
	assert.False(t, irtest.MarshalRejectsCycle(&ir.Document{IRVersion: ir.IRVersion}))
	assert.False(t, irtest.MarshalRejectsCycle(badExtDoc()), "refused, but not as a cycle")
}
