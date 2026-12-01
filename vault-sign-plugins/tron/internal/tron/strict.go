package tron

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/fbsobreira/gotron-sdk/pkg/proto/core"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// MaxRawDataBytes bounds the signed raw_data. A TRC-20 transfer built by the
// node is about 210 bytes; anything larger carries data the plugin does not
// understand and would only burn bandwidth (P001, I7).
const MaxRawDataBytes = 512

const anyTypeURLPrefix = "type.googleapis.com/protocol."

// parseStrictRaw decodes raw_data_hex and accepts it only in the exact
// canonical form the plugin can account for:
//   - txID is SHA-256 of the received bytes, not of a re-serialization;
//   - re-serializing the parsed message reproduces those bytes, so there are
//     no unknown, duplicated or non-canonical fields;
//   - memo (data), scripts, auths, provider, contract name and a non-default
//     permission are absent;
//   - exactly one contract whose Any type URL matches its declared type and
//     whose parameter is itself canonical.
func parseStrictRaw(rawDataHex string) (*core.TransactionRaw, string, int, error) {
	rawBytes, err := hex.DecodeString(strings.TrimPrefix(strings.ToLower(rawDataHex), "0x"))
	if err != nil {
		return nil, "", 0, fmt.Errorf("invalid raw_data_hex")
	}
	if len(rawBytes) == 0 {
		return nil, "", 0, fmt.Errorf("missing raw_data_hex")
	}
	if len(rawBytes) > MaxRawDataBytes {
		return nil, "", 0, fmt.Errorf("raw_data is %d bytes, limit is %d", len(rawBytes), MaxRawDataBytes)
	}
	raw := &core.TransactionRaw{}
	if err := proto.Unmarshal(rawBytes, raw); err != nil {
		return nil, "", 0, fmt.Errorf("unmarshal raw_data: %w", err)
	}
	if err := requireCanonical(raw, rawBytes, "raw_data"); err != nil {
		return nil, "", 0, err
	}
	if len(raw.GetData()) != 0 {
		return nil, "", 0, fmt.Errorf("raw_data.data (memo) must be empty")
	}
	if len(raw.GetScripts()) != 0 {
		return nil, "", 0, fmt.Errorf("raw_data.scripts must be empty")
	}
	if len(raw.GetAuths()) != 0 {
		return nil, "", 0, fmt.Errorf("raw_data.auths must be empty")
	}
	contracts := raw.GetContract()
	if len(contracts) != 1 {
		return nil, "", 0, fmt.Errorf("expected exactly one contract")
	}
	contract := contracts[0]
	if len(contract.GetProvider()) != 0 || len(contract.GetContractName()) != 0 || contract.GetPermissionId() != 0 {
		return nil, "", 0, fmt.Errorf("contract provider, name and permission must be empty")
	}
	if err := requireCanonicalParameter(contract); err != nil {
		return nil, "", 0, err
	}
	sum := sha256.Sum256(rawBytes)
	return raw, hex.EncodeToString(sum[:]), len(rawBytes), nil
}

func requireCanonicalParameter(contract *core.Transaction_Contract) error {
	parameter := contract.GetParameter()
	if parameter == nil {
		return fmt.Errorf("missing contract parameter")
	}
	var message proto.Message
	switch contract.GetType() {
	case core.Transaction_Contract_TransferContract:
		message = &core.TransferContract{}
	case core.Transaction_Contract_TriggerSmartContract:
		message = &core.TriggerSmartContract{}
	case core.Transaction_Contract_AccountCreateContract:
		message = &core.AccountCreateContract{}
	default:
		return fmt.Errorf("unsupported contract type: %s", contract.GetType())
	}
	if want := anyTypeURLPrefix + string(message.ProtoReflect().Descriptor().Name()); parameter.GetTypeUrl() != want {
		return fmt.Errorf("contract parameter type_url %q does not match %s", parameter.GetTypeUrl(), contract.GetType())
	}
	if err := proto.Unmarshal(parameter.GetValue(), message); err != nil {
		return fmt.Errorf("unmarshal contract parameter: %w", err)
	}
	return requireCanonical(message, parameter.GetValue(), "contract parameter")
}

// requireCanonical rejects unknown fields anywhere in the message and any
// encoding that a deterministic re-serialization does not reproduce byte for
// byte (duplicated fields, explicit defaults, reordered fields).
func requireCanonical(message proto.Message, original []byte, name string) error {
	if hasUnknownFields(message.ProtoReflect()) {
		return fmt.Errorf("%s has unknown fields", name)
	}
	encoded, err := proto.MarshalOptions{Deterministic: true}.Marshal(message)
	if err != nil {
		return fmt.Errorf("re-encode %s: %w", name, err)
	}
	if !bytes.Equal(encoded, original) {
		return fmt.Errorf("%s is not canonically encoded", name)
	}
	return nil
}

func hasUnknownFields(message protoreflect.Message) bool {
	if len(message.GetUnknown()) != 0 {
		return true
	}
	found := false
	message.Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		if field.Message() == nil {
			return true
		}
		switch {
		case field.IsList():
			list := value.List()
			for i := 0; i < list.Len() && !found; i++ {
				found = hasUnknownFields(list.Get(i).Message())
			}
		case field.IsMap():
			if field.MapValue().Message() != nil {
				value.Map().Range(func(_ protoreflect.MapKey, item protoreflect.Value) bool {
					found = hasUnknownFields(item.Message())
					return !found
				})
			}
		default:
			found = hasUnknownFields(value.Message())
		}
		return !found
	})
	return found
}
