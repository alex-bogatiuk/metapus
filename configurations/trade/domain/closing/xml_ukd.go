package closing

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// BuildUKDXML generates an official FNS v5.02 XML file (Order No. ED-1-26/29@
// of 19.01.2026, KND 1115133, ON_NKORSCHFDOPPR) in windows-1251 encoding.
func BuildUKDXML(s CorrectionSnapshot, now time.Time, loc *time.Location) (XMLArtifact, error) {
	if loc != nil {
		now = now.In(loc)
	}
	senderID := sanitizeEDOID(s.Seller.EDOParticipantID, "2BM-"+s.Seller.INN)
	recipientID := sanitizeEDOID(s.Buyer.EDOParticipantID, "2BM-"+s.Buyer.INN)
	fileGUID := strings.ToUpper(id.New().String())
	fileID := fmt.Sprintf("ON_NKORSCHFDOPPR_%s_%s_%s_%s_0_0_0_0_0",
		recipientID, senderID, now.Format("20060102"), fileGUID)

	poFact, docName := ukdTitles(s.DocFunction)
	doc := ukdFileXML{
		IDFile:  fileID,
		ProgVer: ProgramVersion,
		FormVer: FormatUKD502,
		Document: ukdDocumentXML{
			KND:          KNDUKD,
			Function:     s.DocFunction.XMLFunction(),
			PoFact:       poFact,
			DocName:      docName,
			DateInfoPr:   now.Format("02.01.2006"),
			TimeInfoPr:   now.Format("15.04.05"),
			EconSubjName: s.Seller.DisplayName(),
			Header:       buildUKDHeader(s),
			Table:        buildUKDTable(s),
			Signer:       buildSignerXML(s.Seller),
		},
	}
	if s.DocFunction.HasTransferFunction() {
		doc.Document.Transfer = buildUKDTransfer(s)
	}

	raw, err := marshalWindows1251(doc)
	if err != nil {
		return XMLArtifact{}, err
	}
	sum := sha256.Sum256(raw)
	return XMLArtifact{
		Format:   FormatUKD502,
		FileID:   fileID,
		FileName: fileID + ".xml",
		Bytes:    raw,
		SHA256:   hex.EncodeToString(sum[:]),
	}, nil
}

func ukdTitles(fn DocFunction) (poFact, docName string) {
	switch fn {
	case FuncKSF:
		return "Документ об изменении стоимости отгруженных товаров (выполненных работ, оказанных услуг), переданных имущественных прав",
			"Корректировочный счет-фактура"
	case FuncUKD2:
		return "Документ об изменении стоимости отгруженных товаров (выполненных работ, оказанных услуг), переданных имущественных прав",
			"Документ об изменении стоимости отгруженных товаров (выполненных работ, оказанных услуг), переданных имущественных прав"
	default:
		return "Документ об изменении стоимости отгруженных товаров (выполненных работ, оказанных услуг), переданных имущественных прав",
			"Корректировочный счет-фактура и документ об изменении стоимости отгруженных товаров (выполненных работ, оказанных услуг), переданных имущественных прав"
	}
}

func buildUKDHeader(s CorrectionSnapshot) ukdHeaderXML {
	orig := ukdOrigInvoiceXML{
		Number: s.Original.Number,
		Date:   s.Original.Date,
	}
	if s.Original.RevisionNo > 0 && s.Original.CorrectionDate != "" {
		orig.Correction = &updCorrectionInfoXML{
			Number: strconv.Itoa(s.Original.RevisionNo),
			Date:   s.Original.CorrectionDate,
		}
	}
	h := ukdHeaderXML{
		Number:   s.Number,
		Date:     s.Date,
		OKVCode:  s.Currency.OKVCode,
		Original: orig,
		Seller:   buildParticipantXML(s.Seller),
		Buyer:    buildParticipantXML(s.Buyer),
		Extra:    &updExtraInfo1XML{CurrencyName: s.Currency.Name},
	}
	if s.RevisionNo > 0 && s.CorrectionDate != "" {
		h.Correction = &ukdCorrectionInfoXML{
			Number: strconv.Itoa(s.RevisionNo),
			Date:   s.CorrectionDate,
		}
	}
	return h
}

func buildUKDTable(s CorrectionSnapshot) ukdTableXML {
	dp := s.Currency.DecimalPlaces
	lines := make([]ukdLineXML, 0, len(s.Lines))
	hasInc, hasDec := false, false
	allExempt := true
	for _, l := range s.Lines {
		if !l.OldVATExempt || !l.NewVATExempt {
			allExempt = false
		}
		if l.IncreaseWithoutVAT > 0 || l.IncreaseVAT > 0 || l.IncreaseTotal > 0 {
			hasInc = true
		}
		if l.DecreaseWithoutVAT > 0 || l.DecreaseVAT > 0 || l.DecreaseTotal > 0 {
			hasDec = true
		}

		noVATDiff := ukdAmountDiffXML{
			Before: formatXMLMoney(l.OldAmountWithoutVAT, dp),
			After:  formatXMLMoney(l.NewAmountWithoutVAT, dp),
		}
		if l.IncreaseWithoutVAT > 0 {
			noVATDiff.Increase = formatXMLMoney(l.IncreaseWithoutVAT, dp)
		}
		if l.DecreaseWithoutVAT > 0 {
			noVATDiff.Decrease = formatXMLMoney(l.DecreaseWithoutVAT, dp)
		}

		totDiff := ukdAmountDiffXML{
			Before: formatXMLMoney(l.OldTotal, dp),
			After:  formatXMLMoney(l.NewTotal, dp),
		}
		if l.IncreaseTotal > 0 {
			totDiff.Increase = formatXMLMoney(l.IncreaseTotal, dp)
		}
		if l.DecreaseTotal > 0 {
			totDiff.Decrease = formatXMLMoney(l.DecreaseTotal, dp)
		}

		taxBefore := updTaxSumXML{}
		if l.OldVATExempt {
			taxBefore.NoVAT = "без НДС"
		} else {
			taxBefore.Amount = formatXMLMoney(l.OldVATAmount, dp)
		}
		taxAfter := updTaxSumXML{}
		if l.NewVATExempt {
			taxAfter.NoVAT = "без НДС"
		} else {
			taxAfter.Amount = formatXMLMoney(l.NewVATAmount, dp)
		}
		var taxDiff *ukdTaxDiffXML
		if l.IncreaseVAT > 0 {
			taxDiff = &ukdTaxDiffXML{Increase: formatXMLMoney(l.IncreaseVAT, dp)}
		} else if l.DecreaseVAT > 0 {
			taxDiff = &ukdTaxDiffXML{Decrease: formatXMLMoney(l.DecreaseVAT, dp)}
		}

		lines = append(lines, ukdLineXML{
			LineNo:           strconv.Itoa(l.LineNo),
			OrigLineNo:       strconv.Itoa(l.OriginalLineNo),
			Name:             l.ItemName,
			OKEIBefore:       l.OKEICode,
			OKEIAfter:        l.OKEICode,
			QtyBefore:        formatXMLQty(l.OldQuantity),
			QtyAfter:         formatXMLQty(l.NewQuantity),
			PriceBefore:      formatXMLMoney(l.OldPriceWithoutVAT, dp),
			PriceAfter:       formatXMLMoney(l.NewPriceWithoutVAT, dp),
			VATRateBefore:    l.OldVATRateLabel,
			VATRateAfter:     l.NewVATRateLabel,
			AmountWithoutVAT: noVATDiff,
			VATBefore:        taxBefore,
			VATAfter:         taxAfter,
			VATDiff:          taxDiff,
			Total:            totDiff,
			Extra: &ukdLineExtraXML{
				UnitBefore: l.Unit,
				UnitAfter:  l.Unit,
			},
		})
	}
	tbl := ukdTableXML{Lines: lines}
	if hasInc {
		t := updTaxSumXML{}
		if allExempt {
			t.NoVAT = "без НДС"
		} else {
			t.Amount = formatXMLMoney(s.IncreaseVAT, dp)
		}
		tbl.TotalIncrease = &updTotalXML{
			AmountWithoutVAT: formatXMLMoney(s.IncreaseWithoutVAT, dp),
			Total:            formatXMLMoney(s.IncreaseTotal, dp),
			VATSum:           t,
		}
	}
	if hasDec {
		t := updTaxSumXML{}
		if allExempt {
			t.NoVAT = "без НДС"
		} else {
			t.Amount = formatXMLMoney(s.DecreaseVAT, dp)
		}
		tbl.TotalDecrease = &updTotalXML{
			AmountWithoutVAT: formatXMLMoney(s.DecreaseWithoutVAT, dp),
			Total:            formatXMLMoney(s.DecreaseTotal, dp),
			VATSum:           t,
		}
	}
	return tbl
}

func buildUKDTransfer(s CorrectionSnapshot) *updTransferWrapperXML {
	basis := updTransferBasisXML{
		Name:   s.Basis.Label,
		Number: s.Basis.Number,
		Date:   s.Basis.Date,
	}
	if basis.Name == "" {
		basis.Name = "Соглашение об изменении стоимости"
	}
	if basis.Number == "" {
		basis.Number = "б/н"
	}
	if basis.Date == "" {
		basis.Date = s.Date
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
			Operation: "Изменение стоимости отгруженных товаров (работ, услуг) согласовано",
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

// ── XML structs for FNS v5.02 (ON_NKORSCHFDOPPR, Order ED-1-26/29@) ───────

type ukdFileXML struct {
	XMLName  xml.Name       `xml:"Файл"`
	IDFile   string         `xml:"ИдФайл,attr"`
	ProgVer  string         `xml:"ВерсПрог,attr"`
	FormVer  string         `xml:"ВерсФорм,attr"`
	Document ukdDocumentXML `xml:"Документ"`
}

type ukdDocumentXML struct {
	KND          string                 `xml:"КНД,attr"`
	Function     string                 `xml:"Функция,attr"`
	PoFact       string                 `xml:"ПоФактХЖ,attr"`
	DocName      string                 `xml:"НаимДокОпр,attr"`
	DateInfoPr   string                 `xml:"ДатаИнфПр,attr"`
	TimeInfoPr   string                 `xml:"ВремИнфПр,attr"`
	EconSubjName string                 `xml:"НаимЭконСубСост,attr"`
	Header       ukdHeaderXML           `xml:"СвКСчФ"`
	Table        ukdTableXML            `xml:"ТаблКСчФ"`
	Transfer     *updTransferWrapperXML `xml:"СвПродПер,omitempty"`
	Signer       signerXML              `xml:"Подписант"`
}

type ukdHeaderXML struct {
	Number     string                `xml:"НомерКСчФ,attr"`
	Date       string                `xml:"ДатаКСчФ,attr"`
	OKVCode    string                `xml:"КодОКВ,attr"`
	Correction *ukdCorrectionInfoXML `xml:"ИспрКСчФ,omitempty"`
	Original   ukdOrigInvoiceXML     `xml:"СчФ"`
	Seller     participantXML        `xml:"СвПрод"`
	Buyer      participantXML        `xml:"СвПокуп"`
	Extra      *updExtraInfo1XML     `xml:"ДопСвФХЖ1,omitempty"`
}

type ukdCorrectionInfoXML struct {
	Number string `xml:"НомИспрКСчФ,attr"`
	Date   string `xml:"ДатаИспрКСчФ,attr"`
}

type ukdOrigInvoiceXML struct {
	Number     string                `xml:"НомерСчФ,attr"`
	Date       string                `xml:"ДатаСчФ,attr"`
	Correction *updCorrectionInfoXML `xml:"ИспрСчФ,omitempty"`
}

type ukdTableXML struct {
	Lines         []ukdLineXML `xml:"СведТов"`
	TotalIncrease *updTotalXML `xml:"ВсегоУвел,omitempty"`
	TotalDecrease *updTotalXML `xml:"ВсегоУм,omitempty"`
}

type ukdLineXML struct {
	LineNo           string           `xml:"НомСтр,attr"`
	OrigLineNo       string           `xml:"ПорНомТовВСЧФ,attr,omitempty"`
	Name             string           `xml:"НаимТов,attr"`
	OKEIBefore       string           `xml:"ОКЕИ_ТовДо,attr,omitempty"`
	OKEIAfter        string           `xml:"ОКЕИ_ТовПосле,attr,omitempty"`
	QtyBefore        string           `xml:"КолТовДо,attr"`
	QtyAfter         string           `xml:"КолТовПосле,attr"`
	PriceBefore      string           `xml:"ЦенаТовДо,attr"`
	PriceAfter       string           `xml:"ЦенаТовПосле,attr"`
	VATRateBefore    string           `xml:"НалСтДо,attr"`
	VATRateAfter     string           `xml:"НалСтПосле,attr"`
	AmountWithoutVAT ukdAmountDiffXML `xml:"СтТовБезНДС"`
	VATBefore        updTaxSumXML     `xml:"СумНалДо"`
	VATAfter         updTaxSumXML     `xml:"СумНалПосле"`
	VATDiff          *ukdTaxDiffXML   `xml:"СумНалРазн,omitempty"`
	Total            ukdAmountDiffXML `xml:"СтТовУчНал"`
	Extra            *ukdLineExtraXML `xml:"ДопСведТов,omitempty"`
}

type ukdAmountDiffXML struct {
	Before   string `xml:"СтоимДоИзм,attr"`
	After    string `xml:"СтоимПослеИзм,attr"`
	Increase string `xml:"СтоимУв,attr,omitempty"`
	Decrease string `xml:"СтоимУм,attr,omitempty"`
}

type ukdTaxDiffXML struct {
	Increase string `xml:"СумУв,omitempty"`
	Decrease string `xml:"СумУм,omitempty"`
}

type ukdLineExtraXML struct {
	UnitBefore string `xml:"НаимЕдИзмДо,attr,omitempty"`
	UnitAfter  string `xml:"НаимЕдИзмПосле,attr,omitempty"`
}
