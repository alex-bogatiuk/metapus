package closing

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math/big"
	"strings"

	"golang.org/x/text/encoding/charmap"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
)

// ValidateUPDXML validates a Windows-1251 FNS v5.03 UPD/SF XML payload against
// structural, normative (2026 VAT rates, OGRNIP date, transfer block) and
// arithmetic invariants. Works in pure Go without external binaries.
func ValidateUPDXML(raw []byte) error {
	if !bytes.HasPrefix(raw, []byte(`<?xml version="1.0" encoding="windows-1251"?>`)) {
		return apperror.NewBusinessRule(CodeXMLInvalid, "XML УПД/СФ должен начинаться с декларации windows-1251")
	}
	var f updFileXML
	if err := decodeWindows1251(raw, &f); err != nil {
		return apperror.NewBusinessRule(CodeXMLInvalid, "Ошибка разбора XML УПД/СФ: "+err.Error())
	}
	if !strings.HasPrefix(f.IDFile, "ON_NSCHFDOPPR_") {
		return apperror.NewBusinessRule(CodeXMLInvalid, "ИдФайл должен начинаться с префикса ON_NSCHFDOPPR_")
	}
	if f.FormVer != FormatUPD503 {
		return apperror.NewBusinessRule(CodeXMLInvalid, fmt.Sprintf("Ожидается версия формата %s, получено %q", FormatUPD503, f.FormVer))
	}
	if f.Document.KND != KNDUPD {
		return apperror.NewBusinessRule(CodeXMLInvalid, fmt.Sprintf("Ожидается КНД %s, получено %q", KNDUPD, f.Document.KND))
	}
	switch f.Document.Function {
	case "СЧФ", "СЧФДОП", "ДОП":
	default:
		return apperror.NewBusinessRule(CodeXMLInvalid, fmt.Sprintf("Недопустимое значение Функция=%q", f.Document.Function))
	}
	if (f.Document.Function == "СЧФДОП" || f.Document.Function == "ДОП") && f.Document.Transfer == nil {
		return apperror.NewBusinessRule(CodeXMLInvalid, "Для УПД (СЧФДОП/ДОП) обязателен блок сведений о передаче <СвПродПер>")
	}
	if f.Document.Invoice.Number == "" || f.Document.Invoice.Date == "" || !_digits3.MatchString(f.Document.Invoice.OKVCode) {
		return apperror.NewBusinessRule(CodeXMLInvalid, "Не заполнены номер, дата или код валюты ОКВ в <СвСчФакт>")
	}
	if err := validateXMLParticipant("СвПрод", f.Document.Invoice.Seller, true); err != nil {
		return err
	}
	if err := validateXMLParticipant("СвПокуп", f.Document.Invoice.Buyer, false); err != nil {
		return err
	}
	if len(f.Document.Table.Lines) == 0 {
		return apperror.NewBusinessRule(CodeXMLInvalid, "В <ТаблСчФакт> отсутствует хотя бы одна строка <СведТов>")
	}
	if _, err := markedRows(f); err != nil {
		return err
	}
	sumWithout := new(big.Rat)
	sumVAT := new(big.Rat)
	sumTotal := new(big.Rat)
	for i, l := range f.Document.Table.Lines {
		if l.Name == "" || !isValidFNSVATLabel(l.VATRate) {
			return apperror.NewBusinessRule(CodeXMLInvalid, fmt.Sprintf("Строка %d: некорректное наименование или ставка НДС %q", i+1, l.VATRate))
		}
		w, err := parseRat(l.AmountWithoutVAT)
		if err != nil {
			return apperror.NewBusinessRule(CodeXMLInvalid, fmt.Sprintf("Строка %d: некорректная СтТовБезНДС", i+1))
		}
		tot, err := parseRat(l.Total)
		if err != nil {
			return apperror.NewBusinessRule(CodeXMLInvalid, fmt.Sprintf("Строка %d: некорректная СтТовУчНал", i+1))
		}
		v := new(big.Rat)
		if l.VATSum.NoVAT == "" {
			v, err = parseRat(l.VATSum.Amount)
			if err != nil {
				return apperror.NewBusinessRule(CodeXMLInvalid, fmt.Sprintf("Строка %d: некорректная СумНал", i+1))
			}
		}
		check := new(big.Rat).Add(w, v)
		if check.Cmp(tot) != 0 {
			return apperror.NewBusinessRule(CodeXMLInvalid, fmt.Sprintf("Строка %d: СтТовБезНДС + СумНал != СтТовУчНал", i+1))
		}
		sumWithout.Add(sumWithout, w)
		sumVAT.Add(sumVAT, v)
		sumTotal.Add(sumTotal, tot)
	}
	totWithout, err := parseRat(f.Document.Table.Total.AmountWithoutVAT)
	if err != nil || totWithout.Cmp(sumWithout) != 0 {
		return apperror.NewBusinessRule(CodeXMLInvalid, "Итог СтТовБезНДСВсего не равен сумме строк")
	}
	totAll, err := parseRat(f.Document.Table.Total.Total)
	if err != nil || totAll.Cmp(sumTotal) != 0 {
		return apperror.NewBusinessRule(CodeXMLInvalid, "Итог СтТовУчНалВсего не равен сумме строк")
	}
	if f.Document.Table.Total.VATSum.NoVAT == "" {
		totVAT, err := parseRat(f.Document.Table.Total.VATSum.Amount)
		if err != nil || totVAT.Cmp(sumVAT) != 0 {
			return apperror.NewBusinessRule(CodeXMLInvalid, "Итог СумНалВсего не равен сумме НДС строк")
		}
	}
	if f.Document.Signer.FIO.Last == "" || f.Document.Signer.FIO.First == "" {
		return apperror.NewBusinessRule(CodeXMLInvalid, "Не заполнен блок <Подписант>")
	}
	return nil
}

// ValidateUKDXML validates a Windows-1251 FNS v5.02 UKD/KSF XML payload (Order ED-1-26/29@).
func ValidateUKDXML(raw []byte) error {
	if !bytes.HasPrefix(raw, []byte(`<?xml version="1.0" encoding="windows-1251"?>`)) {
		return apperror.NewBusinessRule(CodeXMLInvalid, "XML УКД/КСФ должен начинаться с декларации windows-1251")
	}
	var f ukdFileXML
	if err := decodeWindows1251(raw, &f); err != nil {
		return apperror.NewBusinessRule(CodeXMLInvalid, "Ошибка разбора XML УКД/КСФ: "+err.Error())
	}
	if !strings.HasPrefix(f.IDFile, "ON_NKORSCHFDOPPR_") {
		return apperror.NewBusinessRule(CodeXMLInvalid, "ИдФайл должен начинаться с префикса ON_NKORSCHFDOPPR_")
	}
	if f.FormVer != FormatUKD502 {
		return apperror.NewBusinessRule(CodeXMLInvalid, fmt.Sprintf("Ожидается версия формата %s, получено %q", FormatUKD502, f.FormVer))
	}
	if f.Document.KND != KNDUKD {
		return apperror.NewBusinessRule(CodeXMLInvalid, fmt.Sprintf("Ожидается КНД %s, получено %q", KNDUKD, f.Document.KND))
	}
	switch f.Document.Function {
	case "КСЧФ", "КСЧФДИС", "ДИС":
	default:
		return apperror.NewBusinessRule(CodeXMLInvalid, fmt.Sprintf("Недопустимое значение Функция=%q", f.Document.Function))
	}
	if (f.Document.Function == "КСЧФДИС" || f.Document.Function == "ДИС") && f.Document.Transfer == nil {
		return apperror.NewBusinessRule(CodeXMLInvalid, "Для УКД (КСЧФДИС/ДИС) обязателен блок <СвПродПер>")
	}
	if f.Document.Header.Number == "" || f.Document.Header.Date == "" || f.Document.Header.Original.Number == "" || f.Document.Header.Original.Date == "" {
		return apperror.NewBusinessRule(CodeXMLInvalid, "В <СвКСчФ> должны быть заполнены номер, дата КСФ/УКД и реквизиты исходного <СчФ>")
	}
	if err := validateXMLParticipant("СвПрод", f.Document.Header.Seller, true); err != nil {
		return err
	}
	if err := validateXMLParticipant("СвПокуп", f.Document.Header.Buyer, false); err != nil {
		return err
	}
	if len(f.Document.Table.Lines) == 0 {
		return apperror.NewBusinessRule(CodeXMLInvalid, "В <ТаблКСчФ> отсутствует хотя бы одна строка <СведТов>")
	}
	incW, incV, incT := new(big.Rat), new(big.Rat), new(big.Rat)
	decW, decV, decT := new(big.Rat), new(big.Rat), new(big.Rat)
	for i, l := range f.Document.Table.Lines {
		if l.Name == "" || !isValidFNSVATLabel(l.VATRateBefore) || !isValidFNSVATLabel(l.VATRateAfter) {
			return apperror.NewBusinessRule(CodeXMLInvalid, fmt.Sprintf("Строка %d УКД: некорректное наименование или ставка НДС", i+1))
		}
		if err := addOptionalRat(incW, l.AmountWithoutVAT.Increase); err != nil {
			return err
		}
		if err := addOptionalRat(decW, l.AmountWithoutVAT.Decrease); err != nil {
			return err
		}
		if err := addOptionalRat(incT, l.Total.Increase); err != nil {
			return err
		}
		if err := addOptionalRat(decT, l.Total.Decrease); err != nil {
			return err
		}
		if l.VATDiff != nil {
			if err := addOptionalRat(incV, l.VATDiff.Increase); err != nil {
				return err
			}
			if err := addOptionalRat(decV, l.VATDiff.Decrease); err != nil {
				return err
			}
		}
	}
	if f.Document.Table.TotalIncrease != nil {
		w, err := parseRat(f.Document.Table.TotalIncrease.AmountWithoutVAT)
		if err != nil || w.Cmp(incW) != 0 {
			return apperror.NewBusinessRule(CodeXMLInvalid, "Итог ВсегоУвел (без НДС) не равен сумме строк")
		}
		t, err := parseRat(f.Document.Table.TotalIncrease.Total)
		if err != nil || t.Cmp(incT) != 0 {
			return apperror.NewBusinessRule(CodeXMLInvalid, "Итог ВсегоУвел (с НДС) не равен сумме строк")
		}
		if f.Document.Table.TotalIncrease.VATSum.NoVAT == "" {
			v, err := parseRat(f.Document.Table.TotalIncrease.VATSum.Amount)
			if err != nil || v.Cmp(incV) != 0 {
				return apperror.NewBusinessRule(CodeXMLInvalid, "Итог ВсегоУвел (НДС) не равен сумме строк")
			}
		}
	}
	if f.Document.Table.TotalDecrease != nil {
		w, err := parseRat(f.Document.Table.TotalDecrease.AmountWithoutVAT)
		if err != nil || w.Cmp(decW) != 0 {
			return apperror.NewBusinessRule(CodeXMLInvalid, "Итог ВсегоУм (без НДС) не равен сумме строк")
		}
		t, err := parseRat(f.Document.Table.TotalDecrease.Total)
		if err != nil || t.Cmp(decT) != 0 {
			return apperror.NewBusinessRule(CodeXMLInvalid, "Итог ВсегоУм (с НДС) не равен сумме строк")
		}
		if f.Document.Table.TotalDecrease.VATSum.NoVAT == "" {
			v, err := parseRat(f.Document.Table.TotalDecrease.VATSum.Amount)
			if err != nil || v.Cmp(decV) != 0 {
				return apperror.NewBusinessRule(CodeXMLInvalid, "Итог ВсегоУм (НДС) не равен сумме строк")
			}
		}
	}
	if f.Document.Signer.FIO.Last == "" || f.Document.Signer.FIO.First == "" {
		return apperror.NewBusinessRule(CodeXMLInvalid, "Не заполнен блок <Подписант>")
	}
	return nil
}

func validateXMLParticipant(tag string, p participantXML, seller bool) error {
	switch {
	case p.IDInfo.Company != nil:
		if p.IDInfo.Company.Name == "" || !_digits10.MatchString(p.IDInfo.Company.INN) || !_digits9.MatchString(p.IDInfo.Company.KPP) {
			return apperror.NewBusinessRule(CodeXMLInvalid, fmt.Sprintf("<%s>: требуются наименование, 10-значный ИНН и 9-значный КПП юридического лица", tag))
		}
	case p.IDInfo.SoleTrader != nil:
		if !_digits12.MatchString(p.IDInfo.SoleTrader.INN) {
			return apperror.NewBusinessRule(CodeXMLInvalid, fmt.Sprintf("<%s>: для ИП требуется 12-значный ИНН", tag))
		}
		if seller && (!_digits15.MatchString(p.IDInfo.SoleTrader.OGRNIP) || p.IDInfo.SoleTrader.OGRNIPDate == "") {
			return apperror.NewBusinessRule(CodeXMLInvalid, fmt.Sprintf("<%s>: для ИП-продавца требуются ОГРНИП и дата его присвоения", tag))
		}
	case p.IDInfo.Individual != nil:
		if p.IDInfo.Individual.FIO.Last == "" {
			return apperror.NewBusinessRule(CodeXMLInvalid, fmt.Sprintf("<%s>: не заполнено ФИО физлица", tag))
		}
	default:
		return apperror.NewBusinessRule(CodeXMLInvalid, fmt.Sprintf("<%s>: отсутствуют идентификационные сведения <ИдСв>", tag))
	}
	return nil
}

func decodeWindows1251(raw []byte, dst any) error {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.CharsetReader = func(charset string, input io.Reader) (io.Reader, error) {
		if strings.EqualFold(charset, "windows-1251") || strings.EqualFold(charset, "cp1251") {
			return charmap.Windows1251.NewDecoder().Reader(input), nil
		}
		return nil, fmt.Errorf("unsupported charset %q", charset)
	}
	if err := dec.Decode(dst); err != nil {
		return err
	}
	for {
		token, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if data, ok := token.(xml.CharData); !ok || len(bytes.TrimSpace(data)) != 0 {
			return fmt.Errorf("unexpected content after XML document")
		}
	}
}

func parseRat(s string) (*big.Rat, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, fmt.Errorf("empty decimal")
	}
	if len(s) > 40 || strings.Trim(s, "0123456789.-") != "" {
		return nil, fmt.Errorf("invalid decimal")
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, fmt.Errorf("invalid decimal %q", s)
	}
	return r, nil
}

func addOptionalRat(acc *big.Rat, s string) error {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	r, err := parseRat(s)
	if err != nil {
		return apperror.NewBusinessRule(CodeXMLInvalid, "Некорректная числовая сумма в XML: "+err.Error())
	}
	acc.Add(acc, r)
	return nil
}
