package json

import (
	"bytes"
	"fmt"

	jsonv1 "encoding/json"
)

// MarshalLegacyV1NoHTMLEscape reproduces the external provider request body used for HMAC. It uses
// encoding/json v1 semantics, sorted object names, preserved number literals,
// nil maps/slices as null, and Encoder.SetEscapeHTML(false). U+2028 and U+2029
// remain escaped, as required by the v1 encoder contract.
func MarshalLegacyV1NoHTMLEscape(v any) ([]byte, error) {
	raw, err := jsonv1.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("marshal legacy JSON input: %w", err)
	}

	dec := jsonv1.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var normalized any
	if err := dec.Decode(&normalized); err != nil {
		return nil, fmt.Errorf("normalize legacy JSON: %w", err)
	}

	var buf bytes.Buffer
	enc := jsonv1.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(normalized); err != nil {
		return nil, fmt.Errorf("encode legacy JSON: %w", err)
	}
	return bytes.TrimSpace(buf.Bytes()), nil
}
