package postgres

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"

	corejson "github.com/alex-bogatiuk/metapus/internal/core/json"
)

func TestRegisterJSONCodecsUsesProductV2Semantics(t *testing.T) {
	t.Parallel()

	type payload struct {
		Items       []string `json:"items"`
		WaitSeconds int64    `json:"waitSeconds"`
	}

	typeMap := pgtype.NewMap()
	RegisterJSONCodecs(typeMap)
	jsonbType, ok := typeMap.TypeForOID(pgtype.JSONBOID)
	require.True(t, ok)

	value := payload{WaitSeconds: 2}
	encodePlan := jsonbType.Codec.PlanEncode(typeMap, pgtype.JSONBOID, pgtype.TextFormatCode, value)
	require.NotNil(t, encodePlan)
	encoded, err := encodePlan.Encode(value, nil)
	require.NoError(t, err)
	require.JSONEq(t, `{"items":[],"waitSeconds":2}`, string(encoded))

	var decoded payload
	scanPlan := jsonbType.Codec.PlanScan(typeMap, pgtype.JSONBOID, pgtype.TextFormatCode, &decoded)
	require.NotNil(t, scanPlan)
	require.NoError(t, scanPlan.Scan(encoded, &decoded))
	require.Empty(t, decoded.Items)
	require.Equal(t, value.WaitSeconds, decoded.WaitSeconds)

	durationPayload := struct {
		Wait time.Duration `json:"waitSeconds"`
	}{Wait: 2 * time.Second}
	_, err = typeMap.Encode(pgtype.JSONBOID, pgtype.TextFormatCode, durationPayload, nil)
	require.ErrorContains(t, err, "no default representation")
	err = typeMap.Scan(pgtype.JSONBOID, pgtype.TextFormatCode, encoded, &durationPayload)
	require.ErrorContains(t, err, "no default representation")

	raw := corejson.RawMessage(`{"n":9007199254740993}`)
	rawPlan := jsonbType.Codec.PlanEncode(typeMap, pgtype.JSONBOID, pgtype.TextFormatCode, raw)
	require.NotNil(t, rawPlan)
	rawEncoded, err := rawPlan.Encode(raw, nil)
	require.NoError(t, err)
	require.Equal(t, []byte(raw), rawEncoded, "RawMessage must not be marshaled as a base64 string or nested JSON string")
}
