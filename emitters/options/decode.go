// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strconv"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/jsonerror"
)

// versionMember names the member a versioned configuration states its version
// in.
const versionMember = "version"

var (
	// ErrInvalidVersion reports a configuration stating no version, or one that
	// is not a JSON integer of 1 or more, written with no sign, fraction,
	// exponent or leading zero.
	ErrInvalidVersion = errors.New("configuration states no version that is a JSON integer of 1 or more")
	// ErrNewerVersion reports a version past the last a schema holds: the
	// configuration was written for a later Morphic.
	ErrNewerVersion = errors.New("configuration states a version newer than this build knows")
)

// Schema is a configuration's versions. Versions[i] is version i+1, and it
// holds one at least. A Schema is safe for concurrent reads while its Versions
// slice and elements are not mutated.
type Schema[T any] struct {
	Versions []Version[T]
}

// Version is one version of a configuration. A Version is safe for concurrent
// reads while its fields (and any values reachable from Defaults) are not
// mutated and Migrate is safe for concurrent calls.
type Version[T any] struct {
	// Defaults are what a configuration stating this version leaves unset, in
	// the current shape. Decode copies them through their JSON form, a nil list
	// or map as a null, which a type decoding itself has to read.
	Defaults T
	// Migrate changes the raw members, the version member aside, from the
	// shape of the version before into this one's. Nil changes nothing, and
	// version 1's is never called.
	Migrate func(members map[string]jsontext.Value) error
}

// Decode reads raw, a JSON object stating "version", by the rules of
// docs/emitters/contract/options.md: migrated to the current shape, decoded
// strictly over a copy of the stated version's defaults, a null admitted only
// where the member's type is a pointer. It returns the value, the version
// stated, and, for one behind the last, the upgrade report coded behindCode. A
// version that is no integer of 1 or more wraps ErrInvalidVersion, one past
// the last ErrNewerVersion. Any error returns the zero T. A T json/v2 panics on
// panics here, which Registry.Configure returns as the target's breach.
func Decode[T any](schema Schema[T], raw []byte, behindCode string) (value T, stated int, diagnostics []ir.Diagnostic, err error) {
	var zero T
	if err = checkSchema(schema, behindCode); err != nil {
		return zero, 0, nil, err
	}
	members, err := objectMembers(raw)
	if err != nil {
		return zero, 0, nil, err
	}
	lastVersion := len(schema.Versions)
	if stated, err = statedVersion(members, lastVersion); err != nil {
		return zero, 0, nil, err
	}
	delete(members, versionMember)
	migrated, err := migrate(schema, members, stated)
	if err != nil {
		return zero, 0, nil, err
	}

	if value, err = decodeVersion(schema, stated, migrated); err != nil {
		return zero, 0, nil, err
	}
	if stated == lastVersion {
		return value, stated, nil, nil
	}
	// The report is the difference of two decodes of one configuration
	// (docs/emitters/contract/options.md): a setting it writes holds one value
	// in both, whatever the codec merges or replaces, so only defaults differ.
	current, err := decodeVersion(schema, lastVersion, migrated)
	if err != nil {
		return zero, 0, nil, err
	}
	if diagnostics, err = upgradeReport(migrated, value, current, stated, lastVersion, behindCode); err != nil {
		return zero, 0, nil, err
	}
	return value, stated, diagnostics, nil
}

// checkSchema refuses a schema Decode cannot read a configuration by: one
// holding no version, or one with no code to report a version behind under.
func checkSchema[T any](schema Schema[T], behindCode string) error {
	if len(schema.Versions) == 0 {
		return errors.New("options schema holds no version")
	}
	if behindCode == "" {
		return errors.New("options schema: empty code for a configuration behind the last version")
	}
	return nil
}

// objectMembers returns the members of raw, which must be one valid JSON
// object: no name twice, no invalid UTF-8, nothing after it.
func objectMembers(raw []byte) (map[string]jsontext.Value, error) {
	var members map[string]jsontext.Value
	if err := json.Unmarshal(raw, &members,
		jsontext.AllowDuplicateNames(false), jsontext.AllowInvalidUTF8(false)); err != nil {
		return nil, fmt.Errorf("configuration: %w", jsonerror.Describe(err))
	}
	if members == nil {
		return nil, errors.New("configuration: null is not a JSON object")
	}
	return members, nil
}

// statedVersion returns the version members state, a JSON number written as
// the digits of an integer from 1 to lastVersion.
func statedVersion(members map[string]jsontext.Value, lastVersion int) (int, error) {
	written, ok := members[versionMember]
	if !ok {
		return 0, fmt.Errorf("no %q member: %w", versionMember, ErrInvalidVersion)
	}
	// Of the values JSON writes, ParseUint reads only an integer with no sign,
	// fraction or exponent, one past its range as the greatest in it.
	version, err := strconv.ParseUint(string(written), 10, strconv.IntSize-1)
	switch {
	case version > uint64(lastVersion):
		return 0, fmt.Errorf("version %.64q, the last being %d: %w", string(written), lastVersion, ErrNewerVersion)
	case err != nil || version < 1:
		return 0, fmt.Errorf("%q is %.64q: %w", versionMember, string(written), ErrInvalidVersion)
	}
	return int(version), nil
}

// migrate applies each migration from the stated version's successor to the
// last, in order, to members, and returns them as one JSON object.
func migrate[T any](schema Schema[T], members map[string]jsontext.Value, stated int) ([]byte, error) {
	for version := stated + 1; version <= len(schema.Versions); version++ {
		step := schema.Versions[version-1].Migrate
		if step == nil {
			continue
		}
		if err := step(members); err != nil {
			return nil, fmt.Errorf("migrate to options version %d: %w", version, err)
		}
	}
	migrated, err := json.Marshal(members, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("migrated configuration: %w", jsonerror.Describe(err))
	}
	return migrated, nil
}

// decodeVersion decodes migrated over a copy of version's defaults, admitting
// a null only at a pointer.
func decodeVersion[T any](schema Schema[T], version int, migrated []byte) (T, error) {
	var zero T
	// json writes a nil list or map as an empty one, which the upgrade report
	// would tell from the nil one of a version leaving the struct around it out.
	value, err := copyThroughJSON(schema.Versions[version-1].Defaults,
		json.FormatNilSliceAsNull(true), json.FormatNilMapAsNull(true))
	if err != nil {
		return zero, fmt.Errorf("options schema version %d: %w", version, err)
	}
	if err = decodeStrictly(migrated, &value, admitNullAtPointer); err != nil {
		return zero, err
	}
	return value, nil
}
