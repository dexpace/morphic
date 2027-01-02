// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestParams_QueryStringKeywords pins the whole of a querystring binding's
// declared serialization: the 3.2 location, the media type from content carrying
// it alone, and each of style, explode and allowReserved, which 3.2 forbids
// there. One left out is left out of the binding, the query default style with it
// (GitHub #334); one declared lowers as declared, whichever others stand beside
// it, because dropping declared content is an emitter's call rather than a
// compiler's, and is warned of at the keyword (diag.InvalidLocationKeyword's
// GoDoc says why a warning).
func TestParams_QueryStringKeywords(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		written  string
		want     ir.HTTPParamBinding
		reported []string
	}{
		{"none", "", ir.HTTPParamBinding{}, nil},
		{"style", "style: form, ", ir.HTTPParamBinding{Style: "form"}, []string{"style"}},
		{"explode", "explode: false, ", ir.HTTPParamBinding{Explode: new(false)}, []string{"explode"}},
		{
			"style and explode", "style: form, explode: false, ",
			ir.HTTPParamBinding{Style: "form", Explode: new(false)}, []string{"explode", "style"},
		},
		{"allowReserved", "allowReserved: true, ", ir.HTTPParamBinding{AllowReserved: true}, []string{"allowReserved"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.PathsSpecVer("3.2.0", `  /q:
    get:
      operationId: q
      parameters:
        - {name: qs, in: querystring, `+tc.written+`content: {application/x-www-form-urlencoded: {schema: {type: object, properties: {page: {type: string}}}}}}
      responses: {"200": {description: ok}}
`))
			openapitest.RequireNoErrorDiags(t, diags)
			operation := openapitest.FindOperation(t, doc, "q")
			require.Len(t, operation.Bindings.HTTP, 1)
			tc.want.Param = operation.Params[0].ID
			tc.want.Location, tc.want.WireName = ir.HTTPLocationQuerystring, "qs"
			tc.want.ContentType = "application/x-www-form-urlencoded"
			assert.Equal(t, []ir.HTTPParamBinding{tc.want}, operation.Bindings.HTTP[0].ParamBindings)

			assert.Len(t, openapitest.PointersOf(diags, diag.InvalidLocationKeyword), len(tc.reported), "%+v", diags)
			for _, keyword := range tc.reported {
				assert.Equal(t, "parameter field "+keyword+" is not allowed for in=querystring; lowered as declared",
					openapitest.DiagMessageAt(t, diags, diag.InvalidLocationKeyword, ir.SeverityWarning, "/paths/~1q/get/parameters/0/"+keyword))
			}
		})
	}
}
