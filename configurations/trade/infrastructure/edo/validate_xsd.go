// Package edo provides FNS XML schema validation and EDO operator adapters
// (Kontur.Diadoc staging contour and a deterministic local test emulator).
package edo

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/closing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
)

//go:embed schemas/*.xsd
var _schemasFS embed.FS

// SchemaBytes returns the embedded FNS XSD schema for format "5.03" or "5.02".
func SchemaBytes(format string) ([]byte, error) {
	switch format {
	case closing.FormatUPD503:
		return _schemasFS.ReadFile("schemas/ON_NSCHFDOPPR_5_03.xsd")
	case closing.FormatUKD502:
		return _schemasFS.ReadFile("schemas/ON_NKORSCHFDOPPR_5_02.xsd")
	default:
		return nil, fmt.Errorf("unsupported FNS XML format %q", format)
	}
}

// ValidateXML runs the pure-Go domain validator and, if xmllint is installed
// (e.g. in tests or dev environments), additionally verifies the payload
// against the embedded XSD schema. When strictXSD is true, missing xmllint
// returns an error.
func ValidateXML(ctx context.Context, format string, raw []byte, strictXSD bool) error {
	switch format {
	case closing.FormatUPD503:
		if err := closing.ValidateUPDXML(raw); err != nil {
			return err
		}
	case closing.FormatUKD502:
		if err := closing.ValidateUKDXML(raw); err != nil {
			return err
		}
	default:
		return apperror.NewBusinessRule(closing.CodeXMLInvalid, fmt.Sprintf("Неподдерживаемый формат XML %q", format))
	}

	xmllintPath, err := exec.LookPath("xmllint")
	if err != nil {
		if strictXSD {
			return fmt.Errorf("xmllint not found for strict XSD validation: %w", err)
		}
		return nil
	}
	schema, err := SchemaBytes(format)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "metapus-xsd-")
	if err != nil {
		return fmt.Errorf("create temp dir for xsd validation: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	schemaPath := filepath.Join(dir, "schema.xsd")
	xmlPath := filepath.Join(dir, "doc.xml")
	if err := os.WriteFile(schemaPath, schema, 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(xmlPath, raw, 0o600); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, xmllintPath, "--noout", "--schema", schemaPath, xmlPath)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return apperror.NewBusinessRule(closing.CodeXMLInvalid, "XML не прошёл проверку XSD-схемы ФНС "+format+": "+msg)
	}
	return nil
}
