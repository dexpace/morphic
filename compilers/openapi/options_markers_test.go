// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapi_test

import (
	"maps"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/promotion"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
)

// TestSwitchOptions_EveryNameIsAMarker holds each option that switches a
// policy to the marker the policy leaves on what it fills, but for title-names,
// which leaves none, and promotions, whose marker is extension-promotion: a switch spelled as a literal can name a
// marker no code writes, and a marker renamed beside its literal leaves a
// caller switching off a name nothing reads.
func TestSwitchOptions_EveryNameIsAMarker(t *testing.T) {
	t.Parallel()
	markers := map[string]bool{}
	for _, h := range []string{
		string(openapi.NullableInferenceHeuristic), string(openapi.DiscriminatorInferenceHeuristic),
		string(openapi.KindInferenceHeuristic),
		string(openapi.IdempotencyInferenceHeuristic), string(openapi.SecretInferenceHeuristic),
		string(openapi.HTTPDateInferenceHeuristic), string(openapi.ReplacementInferenceHeuristic),
		string(openapi.PaginationInferenceHeuristic), string(promotion.ExtensionPromotionHeuristic),
		string(servicectx.StreamingInferenceHeuristic), string(servicectx.BinaryInferenceHeuristic),
	} {
		markers[h] = true
	}

	var options openapi.Options
	for name := range openapi.SwitchOptions(&options) {
		switch name {
		case "title-names":
			continue
		case "promotions":
			delete(markers, string(promotion.ExtensionPromotionHeuristic))
			continue
		}
		assert.True(t, markers[name], "option %q is no marker a policy leaves", name)
		delete(markers, name)
	}
	assert.Empty(t, markers, "a marker with no option to switch it off")
}

// TestDecodeOptions_RefusesARetiredName pins that an option replacing another is
// no alias of it: the old spelling is an unknown option, refused as any is, and
// the list the refusal prints names its successor, which takes the old value.
func TestDecodeOptions_RefusesARetiredName(t *testing.T) {
	t.Parallel()
	for retired, tc := range map[string]struct {
		successor, value string
		beside           map[string]string
	}{
		"nullable-widening":   {successor: "nullable-inference", value: "false"},
		"locate":              {successor: "ref-map", value: "https://example.com/x/=."},
		"overlay-lax":         {successor: "overlay-allow-unmatched", value: "true", beside: map[string]string{"overlay": "patch.yaml"}},
		"extension-promotion": {successor: "promotions", value: "false"},
	} {
		t.Run(retired, func(t *testing.T) {
			t.Parallel()
			decode := func(name string) error {
				settings := map[string]string{name: tc.value}
				maps.Copy(settings, tc.beside)
				_, err := openapi.New().DecodeOptions(compilers.OptionSet{Settings: settings})
				return err
			}

			err := decode(retired)
			require.Error(t, err)
			assert.ErrorContains(t, err, "unknown option \""+retired+"\"")
			assert.ErrorContains(t, err, tc.successor)

			assert.NoError(t, decode(tc.successor), "the successor is accepted")
		})
	}
}
