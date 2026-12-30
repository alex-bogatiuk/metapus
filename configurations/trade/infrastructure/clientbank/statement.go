// Package clientbank reads the Windows profile of 1CClientBankExchange 1.03.
package clientbank

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/encoding/charmap"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/billing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

var (
	_account = regexp.MustCompile("^[0-9]{20}$")
	_inn     = regexp.MustCompile("^[0-9]{10}([0-9]{2})?$")
	_amount  = regexp.MustCompile("^[0-9]{1,10}[.][0-9]{2}$")
	_number  = regexp.MustCompile("^[0-9]{1,6}$")
)

func invalid() error {
	return apperror.NewValidation("Проверьте выписку 1CClientBankExchange 1.03 (Windows), даты и реквизиты входящих поручений")
}
func hash(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}
func Parse(encoded string, loc *time.Location) ([]billing.Line, error) {
	if len(encoded) > 700000 {
		return nil, invalid()
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(raw) > 512<<10 {
		return nil, invalid()
	}
	text, err := charmap.Windows1251.NewDecoder().Bytes(raw)
	if err != nil || strings.ContainsAny(string(text), "\x00�") {
		return nil, invalid()
	}
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(text), "\r\n", "\n")), "\n")
	if len(lines) < 6 || lines[0] != "1CClientBankExchange" || lines[len(lines)-1] != "КонецФайла" {
		return nil, invalid()
	}
	header := map[string]string{}
	var doc map[string]string
	var account bool
	declared := ""
	seen := map[string]string{}
	result := make([]billing.Line, 0, 16)
	for _, line := range lines[1 : len(lines)-1] {
		if line == "" {
			continue
		}
		if line == "СекцияРасчСчет" && !account && doc == nil {
			account = true
			continue
		}
		if line == "КонецРасчСчет" && account {
			account = false
			continue
		}
		if line == "КонецДокумента" && doc != nil {
			if doc["ДатаПоступило"] != "" {
				if doc["СекцияДокумент"] != "Платежное поручение" || doc["ДатаСписано"] != "" {
					return nil, invalid()
				}
				entry, err := parseEntry(doc, loc)
				if err != nil {
					return nil, err
				}
				if digest, ok := seen[entry.Key]; ok && digest != entry.Digest {
					return nil, invalid()
				}
				seen[entry.Key] = entry.Digest
				result = append(result, entry)
			} else if doc["ДатаСписано"] == "" {
				return nil, invalid()
			}
			doc = nil
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || k == "" || strings.ContainsAny(line, "\r") {
			return nil, invalid()
		}
		if k == "СекцияДокумент" {
			if doc != nil || account {
				return nil, invalid()
			}
			doc = map[string]string{}
		}
		if doc == nil && k == "РасчСчет" {
			v = strings.TrimSpace(v)
			if !_account.MatchString(v) || declared != "" && v != declared {
				return nil, invalid()
			}
			declared = v
		}
		if account {
			continue
		}
		dst := doc
		if dst == nil {
			if k != "ВерсияФормата" && k != "Кодировка" {
				continue
			}
			dst = header
		}
		if _, exists := dst[k]; exists {
			return nil, invalid()
		}
		dst[k] = strings.TrimSpace(v)
	}
	if header["ВерсияФормата"] != "1.03" || header["Кодировка"] != "Windows" || account || doc != nil || len(result) == 0 || len(result) > 500 {
		return nil, invalid()
	}
	for _, l := range result {
		if declared != "" && declared != l.Account {
			return nil, invalid()
		}
	}
	return result, nil
}
func parseEntry(d map[string]string, loc *time.Location) (billing.Line, error) {
	l := billing.Line{Account: d["ПолучательСчет"], RecipientINN: d["ПолучательИНН"], PayerINN: d["ПлательщикИНН"], Number: d["Номер"]}
	date, err := time.ParseInLocation("02.01.2006", d["ДатаПоступило"], loc)
	issued, e := time.ParseInLocation("02.01.2006", d["Дата"], loc)
	if err != nil || e != nil || date.Before(issued) || date.After(time.Now()) || !_account.MatchString(l.Account) || !_account.MatchString(d["ПлательщикСчет"]) || !_inn.MatchString(l.RecipientINN) || !_inn.MatchString(l.PayerINN) || !_number.MatchString(l.Number) || !_amount.MatchString(d["Сумма"]) || d["НазначениеПлатежа"] == "" {
		return l, invalid()
	}
	l.Date = date
	n, err := strconv.ParseInt(strings.ReplaceAll(d["Сумма"], ".", ""), 10, 64)
	if err != nil || n <= 0 {
		return l, invalid()
	}
	l.Amount = types.MinorUnits(n)
	purpose := d["НазначениеПлатежа"]
	for _, word := range strings.Fields(purpose) {
		if v, ok := strings.CutPrefix(word, "INV:"); ok {
			if l.Invoice != "" || v == "" {
				return l, invalid()
			}
			l.Invoice = v
		}
		if v, ok := strings.CutPrefix(word, "SBP:"); ok {
			if l.Payment != "" || !billing.ValidPayment(v) {
				return l, invalid()
			}
			l.Payment = v
		}
	}
	if strings.Count(strings.ToUpper(purpose), "INV:") != boolCount(l.Invoice != "") || strings.Count(strings.ToUpper(purpose), "SBP:") != boolCount(l.Payment != "") {
		return l, invalid()
	}
	l.Key = hash(l.Account, d["ПлательщикСчет"], d["Дата"], strings.TrimLeft(l.Number, "0"))
	l.Digest = hash(l.Key, d["ДатаПоступило"], l.RecipientINN, l.PayerINN, strconv.FormatInt(n, 10), purpose)
	return l, nil
}
func boolCount(v bool) int {
	if v {
		return 1
	}
	return 0
}
