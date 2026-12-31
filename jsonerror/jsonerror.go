// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package jsonerror

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/dexpace/morphic/pathfmt"
)

const (
	// maxValueRunes bounds the runes quoted of a JSON number or string.
	maxValueRunes = 64
	// maxCauseRunes bounds the runes quoted of a cause's own text.
	maxCauseRunes = 256
	// maxNested bounds the errors read inside one another, each held by the
	// cause of the one before. A cause past it keeps its own text.
	maxNested = 8
)

// formattedError is a json error under the message Format gives it.
type formattedError struct {
	message string
	err     error
}

// Error returns the message.
func (e *formattedError) Error() string { return e.message }

// Unwrap returns the error json returned.
func (e *formattedError) Unwrap() error { return e.err }

// Format returns err, an error a call into encoding/json/v2 or jsontext
// returned, under a message for whoever wrote the JSON: the place, by its JSON
// pointer, then what is wrong there and what was wanted, in JSON's words. The
// message is bounded, reads alike in every process and names no Go type, save
// where a type's own decoder does or json refuses the type itself as ill-formed.
// errors.Is and errors.As read err through it. An error json did not return
// itself, one wrapping json's among them, and nil are returned as they are.
func Format(err error) error {
	pointer, fault, ok := read(err, 0)
	if !ok {
		return err
	}
	place := "top-level value"
	if pointer != "" {
		place = pathfmt.Quote(string(pointer))
	}
	return &formattedError{message: place + ": " + fault, err: err}
}

// read returns the place of a json error and what is wrong there, and false for
// any other error. depth counts the errors err is a cause of.
func read(err error, depth int) (pointer jsontext.Pointer, fault string, ok bool) {
	// Asked of err itself, since what wraps a json error has words of its own.
	switch jsonErr := err.(type) {
	case *json.SemanticError:
		return jsonErr.JSONPointer, semanticFault(jsonErr, depth), true
	case *jsontext.SyntacticError:
		return jsonErr.JSONPointer, syntacticFault(jsonErr), true
	default:
		return "", "", false
	}
}

// syntacticFault says what is wrong with JSON that does not parse, or that
// writes a member twice.
func syntacticFault(err *jsontext.SyntacticError) string {
	switch {
	case errors.Is(err.Err, jsontext.ErrDuplicateName):
		return "repeated member"
	case err.Err == nil:
		return fmt.Sprintf("invalid JSON after byte %d", err.ByteOffset)
	default:
		return fmt.Sprintf("invalid JSON after byte %d: %s", err.ByteOffset, bounded(err.Err.Error(), maxCauseRunes))
	}
}

// semanticFault says what is wrong with JSON the type decoded into does not
// admit, or with a value that does not encode.
func semanticFault(err *json.SemanticError, depth int) string {
	inner := jsonErrorIn(err.Err)
	// json parses a number itself, and gives strconv's cause with what it read.
	number := isNumber(err.GoType) && len(err.JSONValue) > 0
	switch {
	case err.Err == nil:
		return mismatch(err)
	case inner != nil && depth < maxNested:
		return bounded(nestedCause(err, inner, depth+1), maxCauseRunes)
	case errors.Is(err.Err, json.ErrUnknownName):
		return "unknown member"
	case number && errors.Is(err.Err, strconv.ErrSyntax):
		return formatNumberSyntaxError(err)
	case number && errors.Is(err.Err, strconv.ErrRange):
		return bounded(string(err.JSONValue), maxValueRunes) + " is out of range"
	default:
		return bounded(err.Err.Error(), maxCauseRunes)
	}
}

// formatNumberSyntaxError says how the number json could not parse is to be
// written: in a string where it read one, as a map's key is and a member tagged
// string, and an integer in its digits alone, since json admits neither 1.0 nor
// 1e0.
func formatNumberSyntaxError(err *json.SemanticError) string {
	want := wanted(err.GoType)
	if err.JSONValue.Kind() == '"' {
		want = "a string holding " + want
	}
	if isInteger(err.GoType) {
		want += ", written with no fraction or exponent"
	}
	return fmt.Sprintf("want %s, got %s", want, bounded(string(err.JSONValue), maxValueRunes))
}

// jsonErrorIn returns the outermost json error in cause's chain, or nil. A
// semantic one is asked for first: it can hold a syntactic one, and never lies
// in one.
func jsonErrorIn(cause error) error {
	if semantic, ok := errors.AsType[*json.SemanticError](cause); ok {
		return semantic
	}
	if syntactic, ok := errors.AsType[*jsontext.SyntacticError](cause); ok {
		return syntactic
	}
	return nil
}

// nestedCause returns the text of outer's cause with that of inner, the json
// error jsonErrorIn found in it, replaced by inner's fault, and its place where
// that is another: a type's own decoder calling json wraps what json returned in
// words of its own.
func nestedCause(outer *json.SemanticError, inner error, depth int) string {
	pointer, fault, _ := read(inner, depth)
	if pointer != "" && pointer != outer.JSONPointer {
		fault = pathfmt.Quote(string(pointer)) + ": " + fault
	}
	return strings.ReplaceAll(outer.Err.Error(), inner.Error(), fault)
}

// mismatch says which kind of value was wanted and which was found, for an
// error json gives no other cause. Such an error does not say that a number is
// wanted in a string, so only a number found where a number type is says it.
func mismatch(err *json.SemanticError) string {
	want, got := wanted(err.GoType), kindName(err.JSONKind)
	switch {
	case got == "":
		return "a type with no JSON form"
	case err.JSONKind == '0' && isNumber(err.GoType):
		return fmt.Sprintf("want a string holding %s, got %s", want, got)
	case want == "" || want == got:
		return got + " is not admitted"
	default:
		return fmt.Sprintf("want %s, got %s", want, got)
	}
}

// kindName names a kind of JSON value, "" for none.
func kindName(kind jsontext.Kind) string {
	switch kind {
	case 'n':
		return "null"
	case 't', 'f':
		return "a boolean"
	case '"':
		return "a string"
	case '0':
		return "a number"
	case '{', '}':
		return "an object"
	case '[', ']':
		return "an array"
	default:
		return ""
	}
}

// isInteger reports whether goType is an integer.
func isInteger(goType reflect.Type) bool {
	return goType != nil && goType.Kind() >= reflect.Int && goType.Kind() <= reflect.Uintptr
}

// isNumber reports whether goType is a number json decodes a JSON number into.
func isNumber(goType reflect.Type) bool {
	return isInteger(goType) || goType != nil && (goType.Kind() == reflect.Float32 || goType.Kind() == reflect.Float64)
}

// wanted names the kind of JSON value json decodes into goType, "" where the
// type alone does not say.
func wanted(goType reflect.Type) string {
	if goType == nil {
		return ""
	}
	if goType == reflect.TypeFor[time.Time]() {
		return "a string"
	}
	switch kind := goType.Kind(); kind {
	case reflect.Bool:
		return "a boolean"
	case reflect.String:
		return "a string"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return "an integer"
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return "an integer of 0 or more"
	case reflect.Float32, reflect.Float64:
		return "a number"
	case reflect.Struct, reflect.Map:
		return "an object"
	case reflect.Array, reflect.Slice:
		// json writes bytes as a base64 string, and a list of any other type of
		// that kind, one with a name of its own, as an array.
		if goType.Elem() == reflect.TypeFor[byte]() {
			return "a string"
		}
		return "an array"
	default:
		return ""
	}
}

// bounded returns text up to limit runes, an ellipsis in place of the rest, on
// one line: each character that does not print is U+FFFD.
func bounded(text string, limit int) string {
	var end int
	for range limit {
		_, size := utf8.DecodeRuneInString(text[end:])
		end += size
	}
	cut := strings.Map(func(character rune) rune {
		if !unicode.IsPrint(character) {
			return unicode.ReplacementChar
		}
		return character
	}, text[:end])
	if end < len(text) {
		return cut + "…"
	}
	return cut
}
