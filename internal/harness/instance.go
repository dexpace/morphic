// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package harness

import (
	"context"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/ir"
)

// codeOutsideType is the validate pass's finding on a default its carrier's
// type does not admit (docs/ir/values.md), which judges each instance.
const codeOutsideType = "pass/invalid-default-value"

// admitted is the instance oracle: each valid instance the case at writes as a
// default must draw no codeOutsideType at its carrier. The validate pass is the
// judge; nothing here reads a value but its kind. It declines a case writing no
// valid instance, one whose compile draws an error, and one whose document
// holds an instance at no carrier, which the judge never met. A Go error
// compiling the case is the writer's or the harness's fault, not the source's,
// so it ends the case as a panic does.
func admitted(ctx context.Context, shardValue *shard, at []int, doc CaseDocument) Verdict {
	var valid []Instance
	for _, in := range doc.Instances {
		if in.Valid {
			valid = append(valid, in)
		}
	}
	if len(valid) == 0 {
		return declined(OracleInstance, DeclineNoInstance)
	}

	got, _ := shardValue.compile(ctx, at) // the case wrote doc, so it writes it again
	if got.err != nil {
		panic(fmt.Errorf("harness: compiling case %v: %w", at, got.err))
	}
	if got.uncompiled() {
		return declined(OracleInstance, DeclineErrorDiagnostic)
	}
	held := carriers(got.doc)
	for _, in := range valid {
		if _, ok := held[in.Node]; !ok {
			return declined(OracleInstance, DeclineNotJudged)
		}
	}
	return excluded(valid, got.diags)
}

// carrier is a place that holds a default as a value: the type it declares
// and the value.
type carrier struct {
	typ ir.TypeRef
	def *ir.Value
}

// carriers returns, by ID, each property, header included, and each parameter
// of doc that holds a default as a value: the places the validate pass judges
// one at.
func carriers(doc *ir.Document) map[string]carrier {
	held := map[string]carrier{}
	ir.WalkDocument(doc, ir.DocumentPath, ir.VisitFunc(func(v reflect.Value, _ ir.WalkPath) bool {
		if property, ok := reflect.TypeAssert[ir.Property](v); ok && property.Default != nil {
			held[string(property.ID)] = carrier{typ: property.Type, def: property.Default}
		}
		if parameter, ok := reflect.TypeAssert[ir.Parameter](v); ok && parameter.Default != nil {
			held[string(parameter.ID)] = carrier{typ: parameter.Type, def: parameter.Default}
		}
		return true
	}))
	return held
}

// excluded is the verdict on instances, each held at its carrier, given what
// the run reported: found, naming each instance a codeOutsideType at its
// carrier excludes, and the message, or passed where none is. The validate
// pass leaves alone a value of another kind than a node a heuristic shaped,
// the kind-inference policy's among them, so the suite's groups, which compile
// under it, need no excuse.
func excluded(instances []Instance, diags []ir.Diagnostic) Verdict {
	var names, lines []string
	for _, in := range instances {
		for _, diagnostic := range diags {
			if diagnostic.Code == codeOutsideType && diagnostic.Provenance.Node == in.Node {
				names = append(names, strconv.Quote(in.Name))
				lines = append(lines, strconv.Quote(in.Name)+": "+diagnostic.Message)
				break
			}
		}
	}
	if len(names) == 0 {
		return passed(OracleInstance)
	}
	return found(OracleInstance, strings.Join(names, ", ")+"\n"+strings.Join(lines, "\n"))
}
