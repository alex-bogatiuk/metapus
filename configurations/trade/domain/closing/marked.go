package closing

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/marking"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// DeliveryLine is one posted receipt line in the supported one-to-one profile.
type DeliveryLine struct {
	Number   int
	OKEI     string
	Quantity types.Quantity
	Codes    []string
}
type MatchedDelivery struct {
	FileID string `json:"fileId"`
	Digest string `json:"digest"`
	Count  int    `json:"count"`
}

func partyINN(p participantXML) string {
	if p.IDInfo.Company != nil {
		return p.IDInfo.Company.INN
	}
	if p.IDInfo.SoleTrader != nil {
		return p.IDInfo.SoleTrader.INN
	}
	return ""
}

func markedRows(f updFileXML) (map[int][]string, error) {
	out := make(map[int][]string)
	seen := make(map[string]bool)
	numbers := make(map[int]bool)
	for _, line := range f.Document.Table.Lines {
		n, err := strconv.Atoi(line.LineNo)
		if err != nil || n <= 0 || numbers[n] {
			return nil, marking.Invalid("Проверьте номера строк УПД")
		}
		numbers[n] = true
		if line.Extra == nil {
			continue
		}
		for _, group := range line.Extra.Marks {
			if len(group.Codes) == 0 {
				return nil, marking.Invalid("Ожидается поэкземплярный УПД с КИЗ")
			}
			for _, code := range group.Codes {
				if len(code) != 31 || code[:2] != "01" || !marking.ValidGTIN(code[2:16]) || code[16:18] != "21" || seen[code] {
					return nil, marking.Invalid("Код идентификации в УПД повреждён или повторяется")
				}
				seen[code] = true
				out[n] = append(out[n], code)
			}
		}
	}
	parts := strings.Split(f.IDFile, "_")
	if len(parts) < 9 || parts[7] != "0" && parts[7] != "1" || (parts[7] == "1") != (len(out) > 0) || len(out) > 0 && f.Document.Function == "СЧФ" {
		return nil, marking.Invalid("Признак маркировки или функция УПД не совпадает с составом строк")
	}
	return out, nil
}

// MatchDelivery verifies the file bytes, not a buyer-supplied list of codes.
// This operation does not verify a signature or send an acceptance.
func MatchDelivery(raw []byte, supplier, organization string, lines []DeliveryLine) (MatchedDelivery, error) {
	var f updFileXML
	if len(raw) > 750000 || bytes.Contains(raw, []byte("<!DOCTYPE")) || ValidateUPDXML(raw) != nil || decodeWindows1251(raw, &f) != nil || f.Document.Invoice.Correction != nil || len(f.IDFile) > 255 {
		return MatchedDelivery{}, marking.Invalid("Нужен первичный УПД 5.03 в кодировке Windows-1251")
	}
	if supplier == "" || organization == "" || partyINN(f.Document.Invoice.Seller) != supplier || partyINN(f.Document.Invoice.Buyer) != organization {
		return MatchedDelivery{}, marking.Invalid("ИНН сторон УПД не совпадают с поступлением")
	}
	codes, err := markedRows(f)
	if err != nil {
		return MatchedDelivery{}, err
	}
	if len(codes) == 0 || len(lines) != len(f.Document.Table.Lines) {
		return MatchedDelivery{}, marking.Invalid("Проверьте строки и коды в УПД и поступлении")
	}
	count := 0
	for i, l := range lines {
		row := f.Document.Table.Lines[i]
		expected := slices.Clone(l.Codes)
		slices.Sort(expected)
		slices.Sort(codes[l.Number])
		qty, err := parseRat(row.Quantity)
		exact, _ := parseRat(l.Quantity.String())
		if row.LineNo != strconv.Itoa(l.Number) || !slices.Equal(expected, codes[l.Number]) || err != nil || qty.Cmp(exact) != 0 || len(expected) > 0 && row.OKEI != l.OKEI {
			return MatchedDelivery{}, marking.Invalid("Не совпадают порядок строк, количество, единица или коды поступления и УПД")
		}
		count += len(expected)
	}
	hash := sha256.Sum256(raw)
	return MatchedDelivery{FileID: f.IDFile, Digest: hex.EncodeToString(hash[:]), Count: count}, nil
}
