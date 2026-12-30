package closing

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/encoding/charmap"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/marking"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// XMLArtifact is a generated, Windows-1251 encoded FNS exchange file.
type XMLArtifact struct {
	Format   string
	FileID   string
	FileName string
	Bytes    []byte
	SHA256   string
}

// BuildUPDXML generates an official FNS v5.03 XML file (Order No. ED-7-26/970@,
// as amended by ED-7-26/1032@, KND 1115131, ON_NSCHFDOPPR) in windows-1251 encoding.
func BuildUPDXML(s PrimarySnapshot, now time.Time, loc *time.Location) (XMLArtifact, error) {
	if loc != nil {
		now = now.In(loc)
	}
	senderID := sanitizeEDOID(s.Seller.EDOParticipantID, "2BM-"+s.Seller.INN)
	recipientID := sanitizeEDOID(s.Buyer.EDOParticipantID, "2BM-"+s.Buyer.INN)
	fileGUID := strings.ToUpper(id.New().String())
	// N2..N6 flags: traceability(0), marking, alcohol(0), tobacco(0), oil(0).
	markingFlag := "0"
	for _, l := range s.Lines {
		if len(l.MarkingCodes) > 0 {
			if !s.DocFunction.HasTransferFunction() {
				return XMLArtifact{}, marking.Invalid("Для маркированной отгрузки нужен УПД")
			}
			markingFlag = "1"
			break
		}
	}
	fileID := fmt.Sprintf("ON_NSCHFDOPPR_%s_%s_%s_%s_0_%s_0_0_0",
		recipientID, senderID, now.Format("20060102"), fileGUID, markingFlag)

	fn := s.DocFunction.XMLFunction()
	poFact, docName := updTitles(s.DocFunction)

	doc := updFileXML{
		IDFile:  fileID,
		ProgVer: ProgramVersion,
		FormVer: FormatUPD503,
		Document: updDocumentXML{
			KND:          KNDUPD,
			Function:     fn,
			PoFact:       poFact,
			DocName:      docName,
			DateInfoPr:   now.Format("02.01.2006"),
			TimeInfoPr:   now.Format("15.04.05"),
			EconSubjName: s.Seller.DisplayName(),
			Invoice:      buildUPDInvoiceInfo(s),
			Table:        buildUPDTable(s),
			Signer:       buildSignerXML(s.Seller),
		},
	}
	if s.DocFunction.HasTransferFunction() {
		doc.Document.Transfer = buildUPDTransfer(s)
	}

	raw, err := marshalWindows1251(doc)
	if err != nil {
		return XMLArtifact{}, err
	}
	sum := sha256.Sum256(raw)
	return XMLArtifact{
		Format:   FormatUPD503,
		FileID:   fileID,
		FileName: fileID + ".xml",
		Bytes:    raw,
		SHA256:   hex.EncodeToString(sum[:]),
	}, nil
}

func updTitles(fn DocFunction) (poFact, docName string) {
	switch fn {
	case FuncSF:
		return "Документ об отгрузке товаров (выполнении работ), передаче имущественных прав (документ об оказании услуг)",
			"Счет-фактура"
	case FuncUPD2:
		return "Документ об отгрузке товаров (выполнении работ), передаче имущественных прав (документ об оказании услуг)",
			"Документ об отгрузке товаров (выполнении работ), передаче имущественных прав (документ об оказании услуг)"
	default:
		return "Документ об отгрузке товаров (выполнении работ), передаче имущественных прав (документ об оказании услуг)",
			"Счет-фактура и документ об отгрузке товаров (выполнении работ), передаче имущественных прав (документ об оказании услуг)"
	}
}

func buildUPDInvoiceInfo(s PrimarySnapshot) updInvoiceInfoXML {
	info := updInvoiceInfoXML{
		Number:  s.Number,
		Date:    s.Date,
		OKVCode: s.Currency.OKVCode,
		Seller:  buildParticipantXML(s.Seller),
		Buyer:   buildParticipantXML(s.Buyer),
		Extra: &updExtraInfo1XML{
			CurrencyName:    s.Currency.Name,
			StateContractID: s.StateContractID,
		},
	}
	if s.RevisionNo > 0 {
		info.Correction = &updCorrectionInfoXML{
			Number: strconv.Itoa(s.RevisionNo),
			Date:   s.CorrectionDate,
		}
	}
	// Shipper / Consignee: filled for shipments containing physical goods or explicit overrides.
	hasGoods := false
	for _, l := range s.Lines {
		if l.SourceKind == SourceGoods {
			hasGoods = true
			break
		}
	}
	if s.Shipper != nil {
		p := buildParticipantXML(*s.Shipper)
		info.Shipper = &updShipperXML{Party: &p}
	} else if hasGoods {
		info.Shipper = &updShipperXML{Same: "он же"}
	}
	if s.Consignee != nil {
		p := buildParticipantXML(*s.Consignee)
		info.Consignee = &p
	} else if hasGoods {
		target := s.Buyer
		if s.Customer != nil {
			target = *s.Customer
		}
		p := buildParticipantXML(target)
		info.Consignee = &p
	}
	// Line 5: Payment document references.
	for _, ref := range parseDocRefs(s.PaymentDocRef) {
		info.PaymentDocs = append(info.PaymentDocs, updPaymentDocXML{Number: ref.number, Date: ref.date})
	}
	// Line 5a: Shipment confirmation document (strictly naming actual document instead of "тот же").
	if s.Basis.Number != "" && s.Basis.Date != "" {
		info.ShipmentDocs = append(info.ShipmentDocs, updShipmentDocXML{
			Name:   s.Basis.Label,
			Number: s.Basis.Number,
			Date:   s.Basis.Date,
		})
	}
	// Line 5b (Decree 26 of 23.01.2026): Advance invoice references in СопрДокФХЖ with РеквНаимДок="АСЧФ".
	for _, ref := range parseDocRefs(s.AdvanceInvoiceRef) {
		info.AccompanyingDocs = append(info.AccompanyingDocs, updAccompanyingDocXML{
			Name:   "АСЧФ",
			Number: ref.number,
			Date:   ref.date,
		})
	}
	return info
}

func buildUPDTable(s PrimarySnapshot) updTableXML {
	dp := s.Currency.DecimalPlaces
	rows := make([]updLineXML, 0, len(s.Lines))
	allExempt := true
	for _, l := range s.Lines {
		if !l.VATExempt {
			allExempt = false
		}
		tax := updTaxSumXML{}
		if l.VATExempt {
			tax.NoVAT = "без НДС"
		} else {
			tax.Amount = formatXMLMoney(l.VATAmount, dp)
		}
		row := updLineXML{
			LineNo:           strconv.Itoa(l.LineNo),
			Name:             l.ItemName,
			OKEI:             l.OKEICode,
			UnitName:         l.Unit,
			Quantity:         formatXMLQty(l.Quantity),
			Price:            formatXMLMoney(l.PriceWithoutVAT, dp),
			AmountWithoutVAT: formatXMLMoney(l.AmountWithoutVAT, dp),
			VATRate:          l.VATRateLabel,
			Total:            formatXMLMoney(l.Total, dp),
			Excise:           updExciseXML{NoExcise: "без акциза"},
			VATSum:           tax,
			Extra: &updLineExtraXML{
				KindFlag: fnsItemKindFlag(l.SourceKind),
				ItemCode: l.ItemCode,
			},
		}
		if len(l.MarkingCodes) > 0 {
			row.Extra.Marks = []updMarkXML{{Codes: l.MarkingCodes}}
		}
		rows = append(rows, row)
	}
	totalTax := updTaxSumXML{}
	if allExempt {
		totalTax.NoVAT = "без НДС"
	} else {
		totalTax.Amount = formatXMLMoney(s.VATAmount, dp)
	}
	return updTableXML{
		Lines: rows,
		Total: updTotalXML{
			AmountWithoutVAT: formatXMLMoney(s.AmountWithoutVAT, dp),
			Total:            formatXMLMoney(s.TotalAmount, dp),
			VATSum:           totalTax,
		},
	}
}

func buildUPDTransfer(s PrimarySnapshot) *updTransferWrapperXML {
	basis := updTransferBasisXML{
		Name:   "Без документа-основания",
		Number: "б/н",
		Date:   s.Date,
	}
	if s.ContractRef != "" {
		basis.Name = "Договор"
		basis.Number = s.ContractRef
	} else if s.Basis.Number != "" {
		basis.Name = s.Basis.Label
		basis.Number = s.Basis.Number
		if s.Basis.Date != "" {
			basis.Date = s.Basis.Date
		}
	}
	personName := s.Seller.Director
	position := "Руководитель"
	if s.Seller.IsSoleTrader() {
		personName = s.Seller.DisplayName()
		position = "Индивидуальный предприниматель"
	}
	last, first, middle := splitFIO(personName)
	return &updTransferWrapperXML{
		Transfer: updTransferXML{
			Operation: "Товары переданы (работы выполнены, услуги оказаны)",
			Date:      s.Date,
			Basis:     basis,
			Person: &updTransferPersonXML{
				Employee: &updEmployeeXML{
					Position: position,
					FIO:      fioXML{Last: last, First: first, Middle: middle},
				},
			},
		},
	}
}

func fnsItemKindFlag(k SourceKind) string {
	switch k {
	case SourceWork:
		return "3"
	case SourceService:
		return "4"
	default:
		return "1"
	}
}

// ── XML structs for FNS v5.03 (ON_NSCHFDOPPR) ─────────────────────────────

type updFileXML struct {
	XMLName  xml.Name       `xml:"Файл"`
	IDFile   string         `xml:"ИдФайл,attr"`
	ProgVer  string         `xml:"ВерсПрог,attr"`
	FormVer  string         `xml:"ВерсФорм,attr"`
	Document updDocumentXML `xml:"Документ"`
}

type updDocumentXML struct {
	KND          string                 `xml:"КНД,attr"`
	Function     string                 `xml:"Функция,attr"`
	PoFact       string                 `xml:"ПоФактХЖ,attr"`
	DocName      string                 `xml:"НаимДокОпр,attr"`
	DateInfoPr   string                 `xml:"ДатаИнфПр,attr"`
	TimeInfoPr   string                 `xml:"ВремИнфПр,attr"`
	EconSubjName string                 `xml:"НаимЭконСубСост,attr"`
	Invoice      updInvoiceInfoXML      `xml:"СвСчФакт"`
	Table        updTableXML            `xml:"ТаблСчФакт"`
	Transfer     *updTransferWrapperXML `xml:"СвПродПер,omitempty"`
	Signer       signerXML              `xml:"Подписант"`
}

type updInvoiceInfoXML struct {
	Number           string                  `xml:"НомерДок,attr"`
	Date             string                  `xml:"ДатаДок,attr"`
	OKVCode          string                  `xml:"КодОКВ,attr"`
	Correction       *updCorrectionInfoXML   `xml:"ИспрСчФ,omitempty"`
	Seller           participantXML          `xml:"СвПрод"`
	Shipper          *updShipperXML          `xml:"ГрузОт,omitempty"`
	Consignee        *participantXML         `xml:"ГрузПолуч,omitempty"`
	PaymentDocs      []updPaymentDocXML      `xml:"СвПРД,omitempty"`
	ShipmentDocs     []updShipmentDocXML     `xml:"ДокПодтвОтгрНом,omitempty"`
	Buyer            participantXML          `xml:"СвПокуп"`
	Extra            *updExtraInfo1XML       `xml:"ДопСвФХЖ1,omitempty"`
	AccompanyingDocs []updAccompanyingDocXML `xml:"СопрДокФХЖ,omitempty"`
}

type updCorrectionInfoXML struct {
	Number string `xml:"НомИспрСчФ,attr"`
	Date   string `xml:"ДатаИспрСчФ,attr"`
}

type updShipperXML struct {
	Party *participantXML `xml:"ГрузОтпр,omitempty"`
	Same  string          `xml:"ОнЖе,omitempty"`
}

type updPaymentDocXML struct {
	Number string `xml:"НомерПРД,attr"`
	Date   string `xml:"ДатаПРД,attr"`
}

type updShipmentDocXML struct {
	Name   string `xml:"РеквНаимДок,attr"`
	Number string `xml:"РеквНомерДок,attr"`
	Date   string `xml:"РеквДатаДок,attr"`
}

type updAccompanyingDocXML struct {
	Name   string `xml:"РеквНаимДок,attr"`
	Number string `xml:"РеквНомерДок,attr"`
	Date   string `xml:"РеквДатаДок,attr"`
}

type updExtraInfo1XML struct {
	CurrencyName    string `xml:"НаимОКВ,attr,omitempty"`
	StateContractID string `xml:"ИдГосКон,attr,omitempty"`
}

type updTableXML struct {
	Lines []updLineXML `xml:"СведТов"`
	Total updTotalXML  `xml:"ВсегоОпл"`
}

type updLineXML struct {
	LineNo           string           `xml:"НомСтр,attr"`
	Name             string           `xml:"НаимТов,attr"`
	OKEI             string           `xml:"ОКЕИ_Тов,attr"`
	UnitName         string           `xml:"НаимЕдИзм,attr,omitempty"`
	Quantity         string           `xml:"КолТов,attr"`
	Price            string           `xml:"ЦенаТов,attr"`
	AmountWithoutVAT string           `xml:"СтТовБезНДС,attr"`
	VATRate          string           `xml:"НалСт,attr"`
	Total            string           `xml:"СтТовУчНал,attr"`
	Excise           updExciseXML     `xml:"Акциз"`
	VATSum           updTaxSumXML     `xml:"СумНал"`
	Extra            *updLineExtraXML `xml:"ДопСведТов,omitempty"`
}

type updExciseXML struct {
	NoExcise string `xml:"БезАкциза,omitempty"`
}

type updTaxSumXML struct {
	Amount string `xml:"СумНал,omitempty"`
	NoVAT  string `xml:"БезНДС,omitempty"`
}

type updMarkXML struct {
	Codes []string `xml:"КИЗ"`
}
type updLineExtraXML struct {
	Marks    []updMarkXML `xml:"НомСредИдентТов,omitempty"`
	KindFlag string       `xml:"ПрТовРаб,attr,omitempty"`
	ItemCode string       `xml:"КодТов,attr,omitempty"`
}

type updTotalXML struct {
	AmountWithoutVAT string       `xml:"СтТовБезНДСВсего,attr"`
	Total            string       `xml:"СтТовУчНалВсего,attr"`
	VATSum           updTaxSumXML `xml:"СумНалВсего"`
}

type updTransferWrapperXML struct {
	Transfer updTransferXML `xml:"СвПер"`
}

type updTransferXML struct {
	Operation string                `xml:"СодОпер,attr"`
	Date      string                `xml:"ДатаПер,attr"`
	Basis     updTransferBasisXML   `xml:"ОснПер"`
	Person    *updTransferPersonXML `xml:"СвЛицПер,omitempty"`
}

type updTransferBasisXML struct {
	Name   string `xml:"РеквНаимДок,attr"`
	Number string `xml:"РеквНомерДок,attr"`
	Date   string `xml:"РеквДатаДок,attr"`
}

type updTransferPersonXML struct {
	Employee *updEmployeeXML `xml:"РабОргПрод,omitempty"`
}

type updEmployeeXML struct {
	Position string `xml:"Должность,attr"`
	FIO      fioXML `xml:"ФИО"`
}

// ── Shared XML helpers (participants, signer, CP1251 encoding) ────────────

type participantXML struct {
	IDInfo  participantIDXML `xml:"ИдСв"`
	Address addressXML       `xml:"Адрес"`
}

type participantIDXML struct {
	Company    *companyIDXML    `xml:"СвЮЛУч,omitempty"`
	SoleTrader *soleTraderIDXML `xml:"СвИП,omitempty"`
	Individual *individualIDXML `xml:"СвФЛУчаст,omitempty"`
}

type companyIDXML struct {
	Name string `xml:"НаимОрг,attr"`
	INN  string `xml:"ИННЮЛ,attr"`
	KPP  string `xml:"КПП,attr,omitempty"`
}

type soleTraderIDXML struct {
	INN        string `xml:"ИННФЛ,attr"`
	OGRNIP     string `xml:"ОГРНИП,attr,omitempty"`
	OGRNIPDate string `xml:"ДатаОГРНИП,attr,omitempty"`
	FIO        fioXML `xml:"ФИО"`
}

type individualIDXML struct {
	INN string `xml:"ИННФЛ,attr,omitempty"`
	FIO fioXML `xml:"ФИО"`
}

type addressXML struct {
	Info addressInfoXML `xml:"АдрИнф"`
}

type addressInfoXML struct {
	CountryCode string `xml:"КодСтр,attr"`
	Text        string `xml:"АдрТекст,attr"`
}

type fioXML struct {
	Last   string `xml:"Фамилия,attr"`
	First  string `xml:"Имя,attr"`
	Middle string `xml:"Отчество,attr,omitempty"`
}

type signerXML struct {
	Position   string `xml:"Должн,attr,omitempty"`
	AuthMethod string `xml:"СпосПодтПолном,attr"`
	FIO        fioXML `xml:"ФИО"`
}

func buildParticipantXML(p PartySnapshot) participantXML {
	idInfo := participantIDXML{}
	switch {
	case p.IsIndividual():
		last, first, middle := splitFIO(p.DisplayName())
		idInfo.Individual = &individualIDXML{
			INN: strings.TrimSpace(p.INN),
			FIO: fioXML{Last: last, First: first, Middle: middle},
		}
	case p.IsSoleTrader():
		name := strings.TrimPrefix(strings.TrimPrefix(p.DisplayName(), "ИП "), "Индивидуальный предприниматель ")
		last, first, middle := splitFIO(name)
		idInfo.SoleTrader = &soleTraderIDXML{
			INN:        strings.TrimSpace(p.INN),
			OGRNIP:     strings.TrimSpace(p.OGRN),
			OGRNIPDate: strings.TrimSpace(p.OGRNIPDate),
			FIO:        fioXML{Last: last, First: first, Middle: middle},
		}
	default:
		idInfo.Company = &companyIDXML{
			Name: p.DisplayName(),
			INN:  strings.TrimSpace(p.INN),
			KPP:  strings.TrimSpace(p.KPP),
		}
	}
	addr := strings.TrimSpace(p.Address)
	if addr == "" {
		addr = "не указан"
	}
	return participantXML{
		IDInfo:  idInfo,
		Address: addressXML{Info: addressInfoXML{CountryCode: "643", Text: addr}},
	}
}

func buildSignerXML(seller PartySnapshot) signerXML {
	if seller.IsSoleTrader() {
		name := strings.TrimPrefix(strings.TrimPrefix(seller.DisplayName(), "ИП "), "Индивидуальный предприниматель ")
		last, first, middle := splitFIO(name)
		return signerXML{
			Position:   "Индивидуальный предприниматель",
			AuthMethod: "1",
			FIO:        fioXML{Last: last, First: first, Middle: middle},
		}
	}
	last, first, middle := splitFIO(seller.Director)
	return signerXML{
		Position:   "Руководитель",
		AuthMethod: "1",
		FIO:        fioXML{Last: last, First: first, Middle: middle},
	}
}

func splitFIO(full string) (last, first, middle string) {
	parts := strings.Fields(strings.TrimSpace(full))
	switch len(parts) {
	case 0:
		return "НеУказано", "НеУказано", ""
	case 1:
		return parts[0], "—", ""
	case 2:
		return parts[0], parts[1], ""
	default:
		return parts[0], parts[1], strings.Join(parts[2:], " ")
	}
}

func sanitizeEDOID(raw, fallback string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		s = strings.TrimSpace(fallback)
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		}
	}
	out := b.String()
	if out == "" {
		return "2BM0000000000"
	}
	if len(out) > 46 {
		return out[:46]
	}
	return out
}

type parsedDocRef struct {
	number string
	date   string
}

// parseDocRefs parses semicolon-separated references like "123 от 10.01.2026; 124 от 12.01.2026"
// as prescribed by Government Decree 26 of 23.01.2026 for lines 5 and 5b.
func parseDocRefs(raw string) []parsedDocRef {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ";")
	out := make([]parsedDocRef, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		part = strings.TrimPrefix(part, "№")
		part = strings.TrimSpace(part)
		if num, dt, ok := strings.Cut(part, " от "); ok {
			out = append(out, parsedDocRef{number: strings.TrimSpace(num), date: strings.TrimSpace(dt)})
		} else {
			out = append(out, parsedDocRef{number: part, date: "01.01.2026"})
		}
	}
	return out
}

func formatXMLMoney(v types.MinorUnits, dp int) string {
	n := v.MinorUnitsValue()
	if dp <= 0 {
		return strconv.FormatInt(n, 10)
	}
	neg := n < 0
	var mag uint64
	if neg {
		mag = uint64(-(n + 1)) + 1
	} else {
		mag = uint64(n)
	}
	s := strconv.FormatUint(mag, 10)
	if len(s) <= dp {
		s = strings.Repeat("0", dp-len(s)+1) + s
	}
	cut := len(s) - dp
	out := s[:cut] + "." + s[cut:]
	if neg {
		return "-" + out
	}
	return out
}

func formatXMLQty(q types.Quantity) string {
	s := q.String()
	if whole, frac, ok := strings.Cut(s, "."); ok {
		frac = strings.TrimRight(frac, "0")
		if frac == "" {
			return whole
		}
		return whole + "." + frac
	}
	return s
}

func marshalWindows1251(v any) ([]byte, error) {
	body, err := xml.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal xml: %w", err)
	}
	var utf8Buf bytes.Buffer
	utf8Buf.WriteString(`<?xml version="1.0" encoding="windows-1251"?>`)
	utf8Buf.WriteByte('\n')
	utf8Buf.Write(body)
	utf8Buf.WriteByte('\n')

	enc := charmap.Windows1251.NewEncoder()
	encoded, err := enc.Bytes(utf8Buf.Bytes())
	if err != nil {
		return nil, fmt.Errorf("encode xml to windows-1251: %w", err)
	}
	return encoded, nil
}
