package printing

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	printmodel "github.com/alex-bogatiuk/metapus/internal/domain/printing"

	"github.com/gomutex/godocx"
	"github.com/gomutex/godocx/common/units"
	"github.com/gomutex/godocx/docx"
	"github.com/gomutex/godocx/wml/stypes"
)

// RenderDOCX writes the printmodel.PrintTable data as a Word .docx file to w.
func RenderDOCX(w io.Writer, data *printmodel.PrintData) error {
	t := data.Table
	if t == nil {
		return fmt.Errorf("printmodel.PrintData.Table is nil — DOCX export requires pre-formatted table data")
	}

	doc, err := godocx.NewDocument()
	if err != nil {
		return fmt.Errorf("create docx document: %w", err)
	}
	defer func() { _ = doc.Close() }()

	// ── Badge ─────────────────────────────────────────────────────────────
	if t.Badge != "" {
		badgePara := doc.AddEmptyParagraph()
		badgePara.Justification(stypes.JustificationLeft)
		badgePara.AddText(t.Badge).Bold(true).Size(9)
	}

	// ── Title ─────────────────────────────────────────────────────────────
	titlePara := doc.AddParagraph(t.Title)
	titlePara.Justification(stypes.JustificationCenter)

	// ── Subtitle ──────────────────────────────────────────────────────────
	subPara := doc.AddParagraph(t.Subtitle)
	subPara.Justification(stypes.JustificationCenter)

	doc.AddEmptyParagraph()

	// ── Header fields (2-column table matching HTML layout) ──────────────
	if len(t.HeaderRows) > 0 {
		headerTbl := doc.AddTable()
		for _, headerRow := range t.HeaderRows {
			r := headerTbl.AddRow()
			for i, hf := range headerRow {
				if i > 0 {
					// gap column between left and right pair
					r.AddCell()
				}
				labelCell := r.AddCell()
				labelCell.AddParagraph(hf.Label)
				valCell := r.AddCell()
				valCell.AddParagraph(hf.Value)
			}
		}
	}

	doc.AddEmptyParagraph()

	// ── Line items table ──────────────────────────────────────────────────
	tbl := doc.AddTable()

	// Header row
	hRow := tbl.AddRow()
	for _, col := range t.Columns {
		cell := hRow.AddCell()
		cell.AddParagraph(col.Label)
	}

	// Formal column indices row (optional)
	if len(t.ColumnNumbers) > 0 {
		nRow := tbl.AddRow()
		for _, num := range t.ColumnNumbers {
			cell := nRow.AddCell()
			p := cell.AddParagraph(num)
			p.Justification(stypes.JustificationCenter)
		}
	}

	// Data rows
	for _, row := range t.Rows {
		r := tbl.AddRow()
		for i, val := range row.Values {
			cell := r.AddCell()
			p := cell.AddParagraph("")
			run := p.AddText(val)
			if row.Emphasis {
				run.Bold(true)
			}
			if t.NumberColumn(i) {
				p.Justification(stypes.JustificationRight)
			}
		}
	}

	doc.AddEmptyParagraph()

	// ── Totals ────────────────────────────────────────────────────────────
	for _, total := range t.Totals {
		p := doc.AddEmptyParagraph()
		p.Justification(stypes.JustificationRight)
		p.AddText(total.Label + " ").Color("444444")
		run := p.AddText(total.Value)
		run.Bold(true)
		if total.Grand {
			run.Size(14)
		}
	}

	if err := addPictures(doc, t.Figures, 6.5, 4.5); err != nil {
		return err
	}

	doc.AddEmptyParagraph()
	doc.AddEmptyParagraph()

	// ── Signatures (layout-driven from printmodel.PrintSignatureBlock) ──────────────
	sigBlocks := make([]*printmodel.PrintSignatureBlock, 0, 1+len(t.ExtraSignatures))
	if t.SignatureBlock != nil && len(t.SignatureBlock.Entries) > 0 {
		sigBlocks = append(sigBlocks, t.SignatureBlock)
	}
	for _, extra := range t.ExtraSignatures {
		if extra != nil && len(extra.Entries) > 0 {
			sigBlocks = append(sigBlocks, extra)
		}
	}
	for idx, sb := range sigBlocks {
		if idx > 0 {
			doc.AddEmptyParagraph()
		}
		switch sb.Layout {
		case printmodel.SignatureLayoutHorizontal:
			sigTbl := doc.AddTable()

			// Row 1: role labels
			labelRow := sigTbl.AddRow()
			for _, entry := range sb.Entries {
				cell := labelRow.AddCell()
				cell.AddParagraph(entry.Role)
			}

			// Row 2: signature lines
			lineRow := sigTbl.AddRow()
			for range sb.Entries {
				cell := lineRow.AddCell()
				cell.AddParagraph("______________________________")
			}

			// Row 3: hint text (from entry, not hardcoded)
			hintRow := sigTbl.AddRow()
			for _, entry := range sb.Entries {
				cell := hintRow.AddCell()
				p := cell.AddParagraph(entry.Hint)
				p.Justification(stypes.JustificationCenter)
			}

		default: // vertical
			for _, entry := range sb.Entries {
				p := doc.AddEmptyParagraph()
				p.AddText(entry.Role).Color("444444").Size(9)
				doc.AddParagraph("______________________________")
				if entry.Hint != "" {
					hp := doc.AddEmptyParagraph()
					hp.AddText(entry.Hint).Color("888888").Size(8)
					hp.Justification(stypes.JustificationCenter)
				}
				doc.AddEmptyParagraph()
			}
		}
	}

	// ── Footnotes ─────────────────────────────────────────────────────────
	if len(t.Footnotes) > 0 {
		doc.AddEmptyParagraph()
		for _, note := range t.Footnotes {
			p := doc.AddEmptyParagraph()
			p.AddText(note).Color("444444").Size(8)
		}
	}

	// ── Photos ────────────────────────────────────────────────────────────
	if len(t.Photos) > 0 {
		doc.AddEmptyParagraph()
		doc.AddEmptyParagraph().AddText(t.PhotosTitle).Bold(true)
		if err := addPictures(doc, t.Photos, 5, 3.5); err != nil {
			return err
		}
	}

	// ── Footer ────────────────────────────────────────────────────────────
	footerPara := doc.AddParagraph("Сформировано автоматически системой Metapus")
	footerPara.Justification(stypes.JustificationCenter)

	return doc.Write(w)
}

// addPictures puts pictures one under another, each with its caption, inside
// a box of width × height inches. The library takes a picture from a file.
func addPictures(doc *docx.RootDoc, pictures []printmodel.PrintPicture, width, height float64) error {
	if len(pictures) == 0 {
		return nil
	}
	dir, err := os.MkdirTemp("", "metapus-docx-")
	if err != nil {
		return fmt.Errorf("prepare docx pictures: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	for i, picture := range pictures {
		if picture.Width <= 0 || picture.Height <= 0 {
			return fmt.Errorf("docx picture %q has no size", picture.Caption)
		}
		extension := ".jpg"
		if picture.MediaType == "image/png" {
			extension = ".png"
		}
		path := filepath.Join(dir, fmt.Sprint(i)+extension)
		if err := os.WriteFile(path, picture.Data, 0o600); err != nil {
			return fmt.Errorf("prepare docx picture: %w", err)
		}
		scale := min(width/float64(picture.Width), height/float64(picture.Height))
		added, err := doc.AddPicture(path, units.Inch(float64(picture.Width)*scale), units.Inch(float64(picture.Height)*scale))
		if err != nil {
			return fmt.Errorf("add docx picture: %w", err)
		}
		added.Para.Justification(stypes.JustificationCenter)
		if picture.Caption != "" {
			caption := doc.AddEmptyParagraph()
			caption.Justification(stypes.JustificationCenter)
			caption.AddText(picture.Caption).Color("444444").Size(9)
		}
	}
	return nil
}
