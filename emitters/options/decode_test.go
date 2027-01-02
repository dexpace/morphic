// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/options"
)

// upgradeCode is the code the tests' schemas report a configuration behind the
// last version under.
const upgradeCode = "emitters/test/outdated-options-version"

// settings is a versioned configuration holding each kind of member Decode
// reads: a string, a struct, a map, a list, a pointer and raw JSON.
type settings struct {
	Name      string            `json:"name,omitempty"`
	Nested    nestedLayer       `json:"nested,omitzero"`
	Rows      map[string]string `json:"rows,omitempty"`
	List      []string          `json:"list,omitempty"`
	FirstPage *int              `json:"firstPage,omitzero"`
	Raw       jsontext.Value    `json:"raw,omitempty"`
}

// firstSettings and secondSettings are a two-version schema's defaults, built
// afresh on each call so no test shares a map or a pointer with another.
func firstSettings() settings {
	page := 1
	return settings{
		Name:      "first",
		Nested:    nestedLayer{Label: "inner"},
		Rows:      map[string]string{"a": "1"},
		List:      []string{"x"},
		FirstPage: &page,
		Raw:       jsontext.Value(`{"a":0,"b":0}`),
	}
}

func secondSettings() settings {
	second := firstSettings()
	second.Name = "second"
	second.Rows = map[string]string{"a": "1", "b": "2"}
	second.Raw = jsontext.Value(`{"a":0,"b":2}`)
	return second
}

// twoVersions is a schema of two versions and no migration.
func twoVersions() options.Schema[settings] {
	return options.Schema[settings]{Versions: []options.Version[settings]{
		{Defaults: firstSettings()},
		{Defaults: secondSettings()},
	}}
}

// decodeSettings decodes raw under twoVersions.
func decodeSettings(raw string) (settings, int, error) {
	value, stated, _, err := options.Decode(twoVersions(), []byte(raw), upgradeCode)
	return value, stated, err
}

func TestDecode_FillsWhatAConfigurationLeavesFromItsStatedVersion(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		raw        string
		wantStated int
		want       func() settings
	}{
		{name: "version 1 alone", raw: `{"version":1}`, wantStated: 1, want: firstSettings},
		{name: "the last version alone", raw: `{"version":2}`, wantStated: 2, want: secondSettings},
		{name: "a version spaced as JSON allows", raw: "{ \"version\" :\n2 }", wantStated: 2, want: secondSettings},
		{name: "a string replaces its default", raw: `{"version":1,"name":"set"}`, wantStated: 1, want: func() settings {
			value := firstSettings()
			value.Name = "set"
			return value
		}},
		{name: "a map merges key by key", raw: `{"version":1,"rows":{"c":"3"}}`, wantStated: 1, want: func() settings {
			value := firstSettings()
			value.Rows["c"] = "3"
			return value
		}},
		{name: "a struct merges member by member", raw: `{"version":2,"nested":{}}`, wantStated: 2, want: secondSettings},
		{name: "a list is replaced whole", raw: `{"version":1,"list":["y"]}`, wantStated: 1, want: func() settings {
			value := firstSettings()
			value.List = []string{"y"}
			return value
		}},
		{name: "raw JSON is replaced whole", raw: `{"version":1,"raw":{"a":1}}`, wantStated: 1, want: func() settings {
			value := firstSettings()
			value.Raw = jsontext.Value(`{"a":1}`)
			return value
		}},
		{name: "a null at a pointer turns it off", raw: `{"version":1,"firstPage":null}`, wantStated: 1, want: func() settings {
			value := firstSettings()
			value.FirstPage = nil
			return value
		}},
		{name: "a null inside raw JSON is kept", raw: `{"version":1,"raw":{"a":null}}`, wantStated: 1, want: func() settings {
			value := firstSettings()
			value.Raw = jsontext.Value(`{"a":null}`)
			return value
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, stated, err := decodeSettings(tc.raw)
			require.NoError(t, err)
			assert.Equal(t, tc.wantStated, stated)
			assert.Empty(t, cmp.Diff(tc.want(), got), "(-want +got)")
		})
	}
}

func TestDecode_RefusesAConfigurationStatingNoVersion(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{
		`{}`, `{"name":"x"}`, `{"Version":1}`,
		`{"version":0}`, `{"version":-1}`, `{"version":1.0}`, `{"version":1e0}`, `{"version":10e-1}`,
		`{"version":"1"}`, `{"version":null}`, `{"version":true}`, `{"version":[1]}`, `{"version":{}}`,
	} {
		t.Run(raw, func(t *testing.T) {
			t.Parallel()
			got, stated, err := decodeSettings(raw)
			require.ErrorIs(t, err, options.ErrInvalidVersion)
			assert.NotErrorIs(t, err, options.ErrNewerVersion)
			assert.Zero(t, stated)
			assert.Empty(t, cmp.Diff(settings{}, got), "(-want +got)")
		})
	}
}

// TestDecode_RefusesANullGivingNoAdvice holds a null's refusal to naming the
// member and the rule alone: leaving the member out, the advice a default
// might suggest, is itself refused where the member is required.
func TestDecode_RefusesANullGivingNoAdvice(t *testing.T) {
	t.Parallel()
	_, _, err := decodeSettings(`{"version":1,"name":null}`)
	assert.EqualError(t, err, `"/name": member written null where no null is admitted`)
}

// TestDecode_SaysAVersionMustBeAJSONInteger holds the refusal of a version
// whose value is one but not written as an integer to saying so, since a
// version of 1 written another way reads as one of 1 or more.
func TestDecode_SaysAVersionMustBeAJSONInteger(t *testing.T) {
	t.Parallel()
	for raw, written := range map[string]string{`{"version":1.0}`: "1.0", `{"version":"1"}`: `"1"`} {
		_, _, err := decodeSettings(raw)
		assert.EqualError(t, err, `"version" is `+strconv.Quote(written)+
			": configuration states no version that is a JSON integer of 1 or more", raw)
	}
}

func TestDecode_RefusesAVersionPastTheLast(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"3", "10", "21", strings.Repeat("9", 40)} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			_, stated, err := decodeSettings(`{"version":` + version + `}`)
			require.ErrorIs(t, err, options.ErrNewerVersion)
			assert.NotErrorIs(t, err, options.ErrInvalidVersion)
			assert.Zero(t, stated)
		})
	}
}

// TestDecode_QuotesAStatedVersionBounded holds a refusal of what a
// configuration states as its version to quoting its first 64 characters.
func TestDecode_QuotesAStatedVersionBounded(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]error{
		`{"version":"` + strings.Repeat("x", 4096) + `"}`: options.ErrInvalidVersion,
		`{"version":` + strings.Repeat("9", 4096) + `}`:   options.ErrNewerVersion,
	} {
		_, _, err := decodeSettings(raw)
		require.ErrorIs(t, err, want)
		assert.Contains(t, err.Error(), strconv.Quote(raw[len(`{"version":`):][:64]))
		assert.Less(t, len(err.Error()), 256)
	}
}

func TestDecode_RefusesWhatIsNotAStrictObject(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		raw       string
		want      error
		syntactic bool
	}{
		{name: "an unknown member", raw: `{"version":1,"bogus":1}`, want: json.ErrUnknownName},
		{name: "an unknown nested member", raw: `{"version":1,"nested":{"bogus":1}}`, want: json.ErrUnknownName},
		{name: "a name in another case", raw: `{"version":1,"Name":"x"}`, want: json.ErrUnknownName},
		{name: "the version in another case beside it", raw: `{"version":1,"VERSION":1}`, want: json.ErrUnknownName},
		{name: "a repeated member", raw: `{"version":1,"name":"a","name":"b"}`, want: jsontext.ErrDuplicateName},
		{name: "a repeated version", raw: `{"version":1,"version":1}`, want: jsontext.ErrDuplicateName},
		{name: "a repeated map key", raw: `{"version":1,"rows":{"a":"1","a":"2"}}`, want: jsontext.ErrDuplicateName},
		{name: "empty input", raw: ``},
		{name: "null", raw: `null`},
		{name: "an array", raw: `[]`},
		{name: "a string", raw: `"x"`},
		{name: "trailing data", raw: `{"version":1} {}`},
		{name: "a member of the wrong type", raw: `{"version":1,"name":1}`},
		{name: "invalid UTF-8 in a value", raw: "{\"version\":1,\"name\":\"\xff\"}", syntactic: true},
		{name: "invalid UTF-8 in a name", raw: "{\"version\":1,\"\xff\":1}", syntactic: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, stated, err := decodeSettings(tc.raw)
			require.Error(t, err)
			if tc.want != nil {
				assert.ErrorIs(t, err, tc.want)
			}
			if tc.syntactic {
				var syntax *jsontext.SyntacticError
				assert.ErrorAs(t, err, &syntax)
				assert.NotErrorIs(t, err, json.ErrUnknownName)
			}
			assert.NotErrorIs(t, err, options.ErrInvalidVersion)
			assert.Zero(t, stated)
			assert.Empty(t, cmp.Diff(settings{}, got), "a refusal returns the zero value (-want +got)")
		})
	}

	t.Run("invalid UTF-8 in a map key", func(t *testing.T) {
		t.Parallel()
		schema := options.Schema[map[string]int]{Versions: []options.Version[map[string]int]{{}}}
		got, stated, _, err := options.Decode(schema, []byte("{\"version\":1,\"k\xff\":1}"), upgradeCode)
		require.Error(t, err)
		var syntax *jsontext.SyntacticError
		assert.ErrorAs(t, err, &syntax)
		assert.NotErrorIs(t, err, json.ErrUnknownName)
		assert.Zero(t, stated)
		assert.Nil(t, got)
	})
}

func TestDecode_RefusesANullButAtAPointer(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		raw     string
		pointer string
	}{
		{raw: `{"version":1,"name":null}`, pointer: "/name"},
		{raw: `{"version":1,"rows":null}`, pointer: "/rows"},
		{raw: `{"version":1,"rows":{"a":null}}`, pointer: "/rows/a"},
		{raw: `{"version":1,"list":null}`, pointer: "/list"},
		{raw: `{"version":1,"list":["a",null]}`, pointer: "/list/1"},
		{raw: `{"version":1,"nested":null}`, pointer: "/nested"},
		{raw: `{"version":1,"nested":{"label":null}}`, pointer: "/nested/label"},
		{raw: `{"version":1,"raw":null}`, pointer: "/raw"},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			t.Parallel()
			got, _, err := decodeSettings(tc.raw)
			require.ErrorIs(t, err, options.ErrNullMember)
			assert.EqualError(t, err, strconv.Quote(tc.pointer)+": "+options.ErrNullMember.Error())
			assert.Empty(t, cmp.Diff(settings{}, got), "(-want +got)")
		})
	}

	for _, raw := range []string{`{"version":1,"firstPage":null}`, `{"version":2,"firstPage":null}`} {
		got, _, err := decodeSettings(raw)
		require.NoError(t, err, "%s: a pointer holds a value for none", raw)
		assert.Nil(t, got.FirstPage, raw)
	}

	// An interface holds a value for none too, as nil, but only a pointer is
	// a member's way to say so.
	interfaces := options.Schema[member[any]]{Versions: []options.Version[member[any]]{{}}}
	_, _, _, err := options.Decode(interfaces, []byte(`{"version":1,"f":null}`), upgradeCode)
	require.ErrorIs(t, err, options.ErrNullMember)
	assert.EqualError(t, err, `"/f": `+options.ErrNullMember.Error())
}

// migrating is a schema of three versions whose migrations record the order
// they ran in: version 2's renames title to name, and version 3's writes
// nothing.
func migrating(ran *[]int) options.Schema[settings] {
	record := func(version int, step func(map[string]jsontext.Value)) func(map[string]jsontext.Value) error {
		return func(members map[string]jsontext.Value) error {
			*ran = append(*ran, version)
			step(members)
			return nil
		}
	}
	return options.Schema[settings]{Versions: []options.Version[settings]{
		{Defaults: firstSettings()},
		{Defaults: secondSettings(), Migrate: record(2, func(members map[string]jsontext.Value) {
			if title, ok := members["title"]; ok {
				members["name"] = title
				delete(members, "title")
			}
		})},
		{Defaults: secondSettings(), Migrate: record(3, func(members map[string]jsontext.Value) {
			if _, ok := members["version"]; ok {
				members["bogus"] = jsontext.Value(`"the version member reached a migration"`)
			}
		})},
	}}
}

func TestDecode_MigratesFromTheStatedVersionsSuccessorInOrder(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		raw     string
		wantRan []int
		want    func() settings
	}{
		{raw: `{"version":1,"title":"old"}`, wantRan: []int{2, 3}, want: func() settings {
			value := firstSettings()
			value.Name = "old"
			return value
		}},
		{raw: `{"version":2,"name":"new"}`, wantRan: []int{3}, want: func() settings {
			value := secondSettings()
			value.Name = "new"
			return value
		}},
		{raw: `{"version":3}`, wantRan: nil, want: secondSettings},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			t.Parallel()
			var ran []int
			got, _, _, err := options.Decode(migrating(&ran), []byte(tc.raw), upgradeCode)
			require.NoError(t, err)
			assert.Equal(t, tc.wantRan, ran)
			assert.Empty(t, cmp.Diff(tc.want(), got), "(-want +got)")
		})
	}

	var ran []int
	_, _, _, err := options.Decode(migrating(&ran), []byte(`{"version":3,"title":"old"}`), upgradeCode)
	require.ErrorIs(t, err, json.ErrUnknownName, "a name the current shape lacks is refused at the last version")
}

// errMigration is what a failing migration returns.
var errMigration = errors.New("the migration refuses")

func TestDecode_WrapsAMigrationsRefusalNamingItsVersion(t *testing.T) {
	t.Parallel()
	refusing := twoVersions()
	refusing.Versions = append(refusing.Versions, options.Version[settings]{
		Defaults: secondSettings(),
		Migrate:  func(map[string]jsontext.Value) error { return errMigration },
	})

	got, stated, report, err := options.Decode(refusing, []byte(`{"version":1}`), upgradeCode)
	require.ErrorIs(t, err, errMigration)
	assert.ErrorContains(t, err, "options version 3")
	assert.Zero(t, stated)
	assert.Empty(t, report)
	assert.Empty(t, cmp.Diff(settings{}, got), "(-want +got)")

	_, _, _, err = options.Decode(refusing, []byte(`{"version":3}`), upgradeCode)
	require.NoError(t, err, "a configuration at the last version migrates nothing")
}

func TestDecode_RefusesASchemaItCannotRead(t *testing.T) {
	t.Parallel()
	uncopyable := func(version int) options.Schema[settings] {
		schema := twoVersions()
		schema.Versions[version-1].Defaults.Name = "\xff"
		return schema
	}
	writingInvalidJSON := twoVersions()
	writingInvalidJSON.Versions[1].Migrate = func(members map[string]jsontext.Value) error {
		members["name"] = jsontext.Value(`{`)
		return nil
	}
	for _, tc := range []struct {
		name     string
		schema   options.Schema[settings]
		code     string
		raw      string
		contains string
	}{
		{name: "no version", schema: options.Schema[settings]{}, code: upgradeCode, raw: `{"version":1}`,
			contains: "holds no version"},
		{name: "no code to report under", schema: twoVersions(), code: "", raw: `{"version":1}`,
			contains: "empty code"},
		{name: "stated defaults it cannot copy", schema: uncopyable(1), code: upgradeCode, raw: `{"version":1}`,
			contains: "options schema version 1: copy defaults"},
		{name: "current defaults it cannot copy", schema: uncopyable(2), code: upgradeCode, raw: `{"version":1}`,
			contains: "options schema version 2: copy defaults"},
		{name: "a migration writing invalid JSON", schema: writingInvalidJSON, code: upgradeCode, raw: `{"version":1}`,
			contains: "migrated configuration"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, stated, report, err := options.Decode(tc.schema, []byte(tc.raw), tc.code)
			require.ErrorContains(t, err, tc.contains)
			assert.Zero(t, stated)
			assert.Empty(t, report)
			assert.Empty(t, cmp.Diff(settings{}, got), "(-want +got)")
		})
	}
}

func TestDecode_WritesNotItsSchema(t *testing.T) {
	t.Parallel()
	schema := twoVersions()

	got, _, _, err := options.Decode(schema, []byte(`{"version":1,"rows":{"c":"3"},"nested":{"label":"x"}}`), upgradeCode)
	require.NoError(t, err)
	assert.Empty(t, cmp.Diff(twoVersions(), schema, cmp.Comparer(sameMigration)), "decoding wrote the schema (-want +got)")

	got.Rows["d"] = "4"
	*got.FirstPage = 9
	got.Raw[0] = '['
	assert.Empty(t, cmp.Diff(twoVersions(), schema, cmp.Comparer(sameMigration)),
		"the value shares a map, a pointer or raw bytes with the defaults (-want +got)")
}

// sameMigration compares two migrations by whether each is set, since Go
// compares no two functions.
func sameMigration(a, b func(map[string]jsontext.Value) error) bool {
	return (a == nil) == (b == nil)
}

// TestDecode_WordsARefusalForItsWriter holds each stage's refusal of JSON to
// words for whoever wrote it, bounded and naming no Go type: the reading of the
// whole object, the decoding of its members, and, for whoever wrote a schema,
// its defaults and its migrations.
func TestDecode_WordsARefusalForItsWriter(t *testing.T) {
	t.Parallel()
	writingInvalidJSON := twoVersions()
	writingInvalidJSON.Versions[1].Migrate = func(members map[string]jsontext.Value) error {
		members["name"] = jsontext.Value(`{`)
		return nil
	}
	versioned := func(schema options.Schema[settings], raw string) func() error {
		return func() error {
			_, _, _, err := options.Decode(schema, []byte(raw), upgradeCode)
			return err
		}
	}
	long := strings.Repeat("k", 1<<20)
	for _, tc := range []struct {
		name   string
		decode func() error
		want   string
	}{
		{"no object", versioned(twoVersions(), `[1]`), "configuration: top-level value: want an object, got an array"},
		{"a repeated member", versioned(twoVersions(), `{"name":"a","name":"b"}`), `configuration: "/name": repeated member`},
		{"an unknown member", versioned(twoVersions(), `{"version":1,"`+long+`":1}`), `"…` + long[:63] + `": unknown member`},
		{"another kind", versioned(twoVersions(), `{"version":1,"rows":{"a":1}}`), `"/rows/a": want a string, got a number`},
		{"a layer of invalid UTF-8", func() error { return decodeLayerOf[layer]("{\"name\":\"\xff\"}") },
			`"/name": invalid JSON after byte 9: invalid UTF-8`},
		{"a migration", versioned(writingInvalidJSON, `{"version":1}`),
			`migrated configuration: "/name": invalid JSON after byte 9: unexpected EOF`},
		{"defaults that do not encode", func() error {
			_, err := options.DecodeLayer(unencodable{Channel: make(chan int)}, []byte(`{}`))
			return err
		}, `copy defaults: "/channel": a type with no JSON form`},
		{"defaults that do not decode", func() error {
			_, err := options.DecodeLayer(member[undecodable]{}, []byte(`{}`))
			return err
		}, `copy defaults: "/f": undecodable refuses every value`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.EqualError(t, tc.decode(), tc.want)
		})
	}
}

// TestDecode_LeavesTheConfigurationUnwritten holds a decode that sorts a
// refused configuration's members to sorting a copy, since the bytes are the
// caller's.
func TestDecode_LeavesTheConfigurationUnwritten(t *testing.T) {
	t.Parallel()
	const written = `{"version":1,"rows":{"b":1,"a":2},"name":[]}`
	raw := []byte(written)
	_, err := options.DecodeLayer(freshDefaults(), raw)
	require.Error(t, err)
	assert.Equal(t, written, string(raw))

	_, _, _, err = options.Decode(twoVersions(), raw, upgradeCode)
	require.Error(t, err)
	assert.Equal(t, written, string(raw))
}

// TestDecode_KeepsRawJSONAsWritten holds a member held as raw JSON to the bytes
// a layer writes it in, and in a versioned configuration, whose members a
// migration can change, to the order and the numbers written.
func TestDecode_KeepsRawJSONAsWritten(t *testing.T) {
	t.Parallel()
	const written = `{"b": 1.0, "a": ["\u0041", {"d":1,"c":2}]}`
	layered, err := options.DecodeLayer(member[jsontext.Value]{}, []byte(`{"f":`+written+`}`))
	require.NoError(t, err)
	assert.Equal(t, written, string(layered.F))

	schema := options.Schema[member[jsontext.Value]]{Versions: []options.Version[member[jsontext.Value]]{{}}}
	versioned, _, _, err := options.Decode(schema, []byte(`{"f":`+written+`,"version":1}`), upgradeCode)
	require.NoError(t, err)
	assert.Equal(t, `{"b":1.0,"a":["A",{"d":1,"c":2}]}`, string(versioned.F))
}

// TestDecode_RefusesOneFaultOfAMap holds a refusal whose fault a map holds, in
// the defaults, in what a migration writes and in what a report encodes, to the
// same one on every run, though Go ranges over a map in no fixed order.
func TestDecode_RefusesOneFaultOfAMap(t *testing.T) {
	t.Parallel()
	faulty := map[string]string{"a": "\xff", "b": "\xff", "c": "\xff"}
	writingInvalidJSON := twoVersions()
	writingInvalidJSON.Versions[1].Migrate = func(members map[string]jsontext.Value) error {
		members["name"], members["list"], members["raw"] = jsontext.Value(`{`), jsontext.Value(`]`), jsontext.Value(`}`)
		return nil
	}
	unreportable := options.Schema[member[map[string]fragile]]{Versions: []options.Version[member[map[string]fragile]]{{}, {}}}
	for name, decode := range map[string]func() error{
		"a report": func() error {
			_, _, _, err := options.Decode(unreportable, []byte(`{"version":1,"f":{"a":"refused","b":"refused","c":"refused"}}`), upgradeCode)
			return err
		},
		"defaults": func() error {
			_, err := options.DecodeLayer(member[map[string]string]{F: faulty}, []byte(`{}`))
			return err
		},
		"a migration": func() error {
			_, _, _, err := options.Decode(writingInvalidJSON, []byte(`{"version":1}`), upgradeCode)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			first := decode()
			require.Error(t, first)
			for range orderRepeats {
				require.EqualError(t, decode(), first.Error())
			}
		})
	}
}
