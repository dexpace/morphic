// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan

import (
	"fmt"

	"github.com/dexpace/morphic/emitters/options"
	"github.com/dexpace/morphic/ir"
)

// CodePolicyOutdated reports, as info, a default of the plan's policy that
// moved between the version a configuration states and the current one.
const CodePolicyOutdated = "emitters/plan/outdated-policy-version"

// Policy holds the plan's injectable heuristics
// (docs/emitters/plan/policy.md). Every field is data from a closed
// vocabulary, never a function, so a policy encodes, compares and hashes as
// what it says, and [Plan.Digest] hashes it.
//
// The zero Policy turns every switch off, OpenUnions, OpenEnums and
// ProtocolEffects among them, and is not the default, which [DefaultPolicy]
// returns and [DecodePolicy] reads a configuration over. It holds the switches
// [Build] reads so far: each other one lands with the plan field that reads
// it.
type Policy struct {
	// OpenUnions sets [Type.AllowsUnknown] on every closed union and every
	// polymorphic base, a model with a Discriminator or Abstract, leaving
	// closed only those the IR marks InputOnly, marked Inferred
	// (docs/emitters/plan/policy.md#a-union-keeps-a-variant-it-does-not-know).
	// A model narrowing a union is not read yet: it lands with
	// Type.Composed, which bounds the reading of its unions.
	OpenUnions bool `json:"openUnions"`
	// OpenEnums sets [Type.AllowsUnknown] on every closed enum with a surviving
	// member and no effective FallbackMember after Enum.Constraints filters a
	// non-flags enum's members, marked Inferred
	// (docs/emitters/plan/policy.md#an-enum-keeps-a-value-it-does-not-list).
	OpenEnums bool `json:"openEnums"`
	// StrictExclusive sets [Type.StrictOneOf] on every one_of union, which then
	// refuses a value two of its variants admit unless its constraints single
	// one out.
	StrictExclusive bool `json:"strictExclusive"`
	// ProtocolEffects gives an operation that declares no Idempotency the
	// effects every one of its bindings defines, marked Inferred
	// (docs/emitters/plan/policy.md#an-operations-effects-come-from-its-binding).
	ProtocolEffects bool `json:"protocolEffects"`
}

// policySchema holds each version of the policy's configuration
// (docs/emitters/plan/policy.md#the-policy-is-data), built afresh on each
// call. Version 1 holds the default the document names for each member: a
// member joining Policy joins it with that default (GitHub #2617).
func policySchema() options.Schema[Policy] {
	return options.Schema[Policy]{Versions: []options.Version[Policy]{
		{Defaults: Policy{OpenUnions: true, OpenEnums: true, ProtocolEffects: true}},
	}}
}

// DefaultPolicy returns the defaults of the policy's version, the policy a
// configuration stating only that version decodes to, so a caller building
// one in Go starts from it rather than transcribing it. A version past the
// last is an error wrapping [options.ErrNewerVersion], and one below 1 an
// error.
func DefaultPolicy(version int) (Policy, error) {
	versions := policySchema().Versions
	if version < 1 {
		return Policy{}, fmt.Errorf("plan policy version %d: versions run from 1", version)
	}
	if version > len(versions) {
		return Policy{}, fmt.Errorf("plan policy version %d, the last being %d: %w",
			version, len(versions), options.ErrNewerVersion)
	}
	return versions[version-1].Defaults, nil
}

// DecodePolicy reads raw, the plan's configuration stating its version, as
// [options.Decode] reads every versioned configuration: over that version's
// defaults, reporting each default a later version moves under
// [CodePolicyOutdated].
func DecodePolicy(raw []byte) (policy Policy, version int, diagnostics []ir.Diagnostic, err error) {
	return options.Decode(policySchema(), raw, CodePolicyOutdated)
}
