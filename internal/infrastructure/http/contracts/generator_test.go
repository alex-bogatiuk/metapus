package contracts

import (
	"strings"
	"testing"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/httpvalue"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/jsoncodec"
	"github.com/stretchr/testify/require"
)

type presenceFixture struct {
	Optional *id.ID               `json:"optional,omitempty"`
	Nullable *id.ID               `json:"nullable"`
	False    bool                 `json:"false,omitempty"`
	Zero     int                  `json:"zero,omitempty"`
	OmitZero int                  `json:"omitZero,omitzero"`
	Money    httpvalue.MinorUnits `json:"money,omitempty"`
	Time     time.Time            `json:"time,omitzero"`
	Quantity types.Quantity       `json:"quantity"`
	Secret   string               `json:"-"`
}

func TestGenerationUsesHTTPFacadePresenceAndSpecialTypes(t *testing.T) {
	output, err := Generate([]Contract{Response[presenceFixture]("Presence")})
	require.NoError(t, err)
	for _, line := range []string{
		`"optional"?: string`, `"nullable": string | null`, `"false": boolean`, `"zero": number`,
		`"omitZero"?: number`, `"money": MinorUnits`, `"time"?: string`, `"quantity": number`,
	} {
		require.Contains(t, string(output), line)
	}
	require.NotContains(t, string(output), `"optional"?: string | null`)
	require.NotContains(t, string(output), "Secret")
	type input struct {
		Required       *httpvalue.MinorUnits `json:"amount" binding:"required"`
		Optional       *httpvalue.MinorUnits `json:"optional,omitempty"`
		Quantity       types.Quantity        `json:"quantity" binding:"required"`
		Values         []string              `json:"values"`
		Nullable       []string              `json:"nullable" contract:"nullable"`
		RequiredValues []string              `json:"requiredValues" binding:"required" contract:"nullable"`
	}
	output, err = Generate([]Contract{Request[input]("Input")})
	require.NoError(t, err)
	require.Contains(t, string(output), `"amount": MinorUnits`)
	require.NotContains(t, string(output), `"amount": MinorUnits | null`)
	require.Contains(t, string(output), `"optional"?: MinorUnits | null`)
	require.Contains(t, string(output), `"quantity": number | string`)
	require.Contains(t, string(output), "\"nullable\"?: Array<string> | null\n")
	require.Contains(t, string(output), "\"values\"?: Array<string>\n")
	require.Contains(t, string(output), "\"requiredValues\": Array<string>\n")
	schemas, err := GenerateSchemas([]Contract{Response[presenceFixture]("Presence"), Request[input]("Input")})
	require.NoError(t, err)
	for _, line := range []string{
		`"optional": z.string().optional()`, `"nullable": z.string().nullable()`,
		`"false": z.boolean()`, `"zero": z.number().int()`, `"omitZero": z.number().int().optional()`,
		`"amount": minorUnitsSchema`, `"optional": minorUnitsSchema.nullable().optional()`,
		`"nullable": z.array(z.string()).nullable().optional(),`,
		`"values": z.array(z.string()).optional(),`, `"requiredValues": z.array(z.string()),`,
	} {
		require.Contains(t, string(schemas), line)
	}
}

func TestByteCollectionsMatchHTTPCodec(t *testing.T) {
	type bytesFixture struct {
		Slice []byte  `json:"slice"`
		Array [2]byte `json:"array"`
	}
	encoded, err := jsoncodec.Marshal(bytesFixture{Slice: []byte{1, 2}, Array: [2]byte{1, 2}})
	require.NoError(t, err)
	require.JSONEq(t, `{"slice":"AQI=","array":"AQI="}`, string(encoded))
	output, err := GenerateSchemas([]Contract{Response[bytesFixture]("Bytes")})
	require.NoError(t, err)
	require.Contains(t, string(output), `"slice": z.string()`)
	require.Contains(t, string(output), `"array": z.string()`)
}

func TestOptionalIDContract(t *testing.T) {
	type request struct {
		BrandID httpvalue.OptionalID `json:"brandId,omitempty"`
	}
	contracts := []Contract{Request[request]("BrandRequest")}
	output, err := Generate(contracts)
	require.NoError(t, err)
	require.Contains(t, string(output), `"brandId"?: string | null`)
	schemas, err := GenerateSchemas(contracts)
	require.NoError(t, err)
	require.Contains(t, string(schemas), `"brandId": z.guid().refine(value => value !== "00000000-0000-0000-0000-000000000000").nullable().optional()`)
}

type customWire struct{ Internal string }

func (customWire) MarshalJSON() ([]byte, error) { return []byte(`"custom"`), nil }

func TestGenerationRejectsUnknownCustomCodecs(t *testing.T) {
	_, err := Generate([]Contract{Response[customWire]("Custom")})
	require.ErrorContains(t, err, "requires an explicit HTTP mapping")
	type stringNumber struct {
		Count int64 `json:"count,string"`
	}
	_, err = Generate([]Contract{Response[stringNumber]("StringNumber")})
	require.ErrorContains(t, err, "requires an explicit HTTP projection")
}

type layerShared struct {
	Value string `json:"value"`
}
type layerOwn struct {
	Shared layerShared `json:"shared"`
	Note   string      `json:"note"`
}

func TestConfigurationLayerImportsPlatformTypesInsteadOfRedeclaringThem(t *testing.T) {
	platform := []Contract{Response[layerShared]("SharedResponse")}
	base, err := NewLayer(PlatformModules, platform)
	require.NoError(t, err)
	modules := Modules{Declarations: "@/configuration/probe/types/generated/http-contracts", Schemas: "@/configuration/probe/lib/generated/http-contract-schemas"}
	roots := []Contract{Response[layerOwn]("OwnResponse"), Response[layerShared]("SharedResponse")}
	endpoints := []RouteContract{
		{Scope: "probe", Method: "GET", Path: "/own", Response: "OwnResponse"},
		{Scope: "probe", Method: "GET", Path: "/shared", Response: "SharedResponse"},
	}
	declarations, err := GenerateOn(base, modules, roots, endpoints, false)
	require.NoError(t, err)
	require.Contains(t, string(declarations), `import type * as Platform from "@/types/generated/http-contracts"`)
	require.Contains(t, string(declarations), `"shared": Platform.SharedResponse`)
	require.NotContains(t, string(declarations), "export type SharedResponse")
	require.NotContains(t, string(declarations), "MinorUnits", "only used imports are emitted")
	schemas, err := GenerateOn(base, modules, roots, endpoints, true)
	require.NoError(t, err)
	require.Contains(t, string(schemas), `import * as Platform from "@/lib/generated/http-contract-schemas"`)
	require.Contains(t, string(schemas), `"shared": Platform.SharedResponseSchema`)
	routes, err := GenerateRoutesOn(base, modules, roots, endpoints)
	require.NoError(t, err)
	require.Contains(t, string(routes), "response: Wire.OwnResponseSchema")
	require.Contains(t, string(routes), "response: Platform.SharedResponseSchema")
	// A configuration cannot reuse a platform name for another shape.
	_, err = GenerateOn(base, modules, []Contract{Response[layerOwn]("SharedResponse")}, endpoints, false)
	require.ErrorContains(t, err, "already declared by the platform")
}

func TestConfigurationRegistrationWithoutRoutesEmitsEmptyModule(t *testing.T) {
	base, err := NewLayer(PlatformModules, nil)
	require.NoError(t, err)
	for _, runtime := range []bool{false, true} {
		output, err := GenerateOn(base, Modules{}, []Contract{Response[layerOwn]("Unrouted")}, nil, runtime)
		require.NoError(t, err)
		var statements []string
		for _, line := range strings.Split(string(output), "\n") {
			if line != "" && !strings.HasPrefix(line, "//") {
				statements = append(statements, line)
			}
		}
		require.Equal(t, []string{"export {}"}, statements)
	}
}

func TestConfigurationGeneratesOnlyReachableContracts(t *testing.T) {
	base, err := NewLayer(PlatformModules, nil)
	require.NoError(t, err)
	roots := []Contract{
		Response[layerShared]("Nested"),
		Response[layerShared]("UnusedAlias"),
		Response[layerOwn]("First"),
		Response[layerOwn]("Second"),
		Response[layerOwn]("ResponseRow"),
		Request[layerShared]("RequestRow"),
		Request[layerOwn]("UnusedWrite"),
	}
	routes := []RouteContract{{
		ResponseVariants:    []string{"First", "Second"},
		RequestPartSchemas:  map[string]string{"rows": "RequestRow"},
		ResponsePartSchemas: map[string]string{"rows": "ResponseRow"},
	}}
	for _, runtime := range []bool{false, true} {
		output, err := GenerateOn(base, Modules{}, roots, routes, runtime)
		require.NoError(t, err)
		for _, name := range []string{"First", "Second", "ResponseRow", "RequestRow", "Nested"} {
			require.Contains(t, string(output), name)
		}
		require.NotContains(t, string(output), "Unused")
	}
}
