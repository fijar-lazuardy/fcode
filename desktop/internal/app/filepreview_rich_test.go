package app

import (
	"archive/zip"
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func makeSamplePDF() []byte {
	var buf bytes.Buffer
	var offsets []int
	obj := func(body string) {
		offsets = append(offsets, buf.Len())
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	buf.WriteString("%PDF-1.4\n")
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj("<< /Type /Pages /Kids [3 0 R 5 0 R] /Count 2 >>")
	obj("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 200] /Resources << /Font << /F1 7 0 R >> >> /Contents 4 0 R >>")
	s1 := "0.14 0.39 0.92 rg 20 120 260 60 re f 0.93 0.27 0.27 rg 20 30 120 70 re f 0.13 0.77 0.37 rg 160 30 120 70 re f 1 1 1 rg BT /F1 20 Tf 36 144 Td (Page 1 PDF) Tj ET"
	obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(s1), s1))
	obj("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 200] /Resources << /Font << /F1 7 0 R >> >> /Contents 6 0 R >>")
	s2 := "0.96 0.62 0.04 rg 20 40 260 120 re f 0.09 0.09 0.11 rg BT /F1 20 Tf 36 95 Td (Page 2 PDF) Tj ET"
	obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(s2), s2))
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")

	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, off := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return buf.Bytes()
}

func makeZip(entries map[string]string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range entries {
		w, _ := zw.Create(name)
		_, _ = w.Write([]byte(body))
	}
	_ = zw.Close()
	return buf.Bytes()
}

func makeSampleXLSX() []byte {
	return makeZip(map[string]string{
		"xl/workbook.xml": `<?xml version="1.0" encoding="UTF-8"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets>
    <sheet name="Revenue" sheetId="1" r:id="rId1"/>
    <sheet name="Notes" sheetId="2" r:id="rId2"/>
  </sheets>
</workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Target="worksheets/sheet1.xml"/>
  <Relationship Id="rId2" Target="/xl/worksheets/sheet2.xml"/>
</Relationships>`,
		"xl/sharedStrings.xml": `<?xml version="1.0" encoding="UTF-8"?>
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <si><t>Quarter</t></si>
  <si><t>Amount</t></si>
  <si><t>Active</t></si>
  <si><t>Q1</t></si>
  <si><t>Q2</t></si>
  <si><t>Topic</t></si>
  <si><t>Owner</t></si>
  <si><t>Billing</t></si>
  <si><t>Maya</t></si>
</sst>`,
		"xl/worksheets/sheet1.xml": `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="C1" t="s"><v>2</v></c></row>
    <row r="2"><c r="A2" t="s"><v>3</v></c><c r="B2"><v>1200</v></c><c r="C2" t="b"><v>1</v></c></row>
    <row r="3"><c r="A3" t="s"><v>4</v></c><c r="B3"><v>1850</v></c><c r="C3" t="b"><v>0</v></c></row>
  </sheetData>
</worksheet>`,
		"xl/worksheets/sheet2.xml": `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1"><c r="A1" t="s"><v>5</v></c><c r="C1" t="s"><v>6</v></c></row>
    <row r="2"><c r="A2" t="s"><v>7</v></c><c r="C2" t="s"><v>8</v></c></row>
  </sheetData>
</worksheet>`,
	})
}

func makeSampleDOCX() []byte {
	return makeZip(map[string]string{
		"word/document.xml": `<?xml version="1.0" encoding="UTF-8"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Release Plan</w:t></w:r></w:p>
    <w:p>
      <w:r><w:t xml:space="preserve">Ship </w:t></w:r>
      <w:r><w:rPr><w:b/></w:rPr><w:t>native previews</w:t></w:r>
      <w:r><w:t xml:space="preserve"> for </w:t></w:r>
      <w:r><w:rPr><w:i/></w:rPr><w:t>desktop</w:t></w:r>
      <w:r><w:t>.</w:t></w:r>
    </w:p>
    <w:p><w:pPr><w:numPr><w:numId w:val="1"/></w:numPr></w:pPr><w:r><w:t>PDF pages via PDFium</w:t></w:r></w:p>
    <w:p><w:pPr><w:numPr><w:numId w:val="1"/></w:numPr></w:pPr><w:r><w:t>DOCX and XLSX extraction</w:t></w:r></w:p>
    <w:tbl>
      <w:tr>
        <w:tc><w:p><w:r><w:t>Format</w:t></w:r></w:p></w:tc>
        <w:tc><w:p><w:r><w:t>Status</w:t></w:r></w:p></w:tc>
      </w:tr>
      <w:tr>
        <w:tc><w:p><w:r><w:t>PDF</w:t></w:r></w:p></w:tc>
        <w:tc><w:p><w:r><w:t>Inline</w:t></w:r></w:p></w:tc>
      </w:tr>
      <w:tr>
        <w:tc><w:p><w:r><w:t>PPTX</w:t></w:r></w:p></w:tc>
        <w:tc><w:r><w:t>ignored</w:t></w:r><w:p><w:r><w:t>Download</w:t></w:r></w:p></w:tc>
      </w:tr>
    </w:tbl>
  </w:body>
</w:document>`,
	})
}

func TestPDFPreviewNavigatesZoomsAndFallsBack(t *testing.T) {
	files := map[string][]byte{
		"deck.pdf":    makeSamplePDF(),
		"corrupt.pdf": []byte("%PDF-1.7 broken"),
		"huge.pdf":    bytes.Repeat([]byte("%"), maxImageBytes+1),
	}
	h, gp := openFiles(t, files, "deck.pdf")
	t.Cleanup(h.a.pdfs.Unload)
	if got := ui.Untrack(gp.fileViewState); got != "pdf" {
		t.Fatalf("deck.pdf state = %q, want pdf", got)
	}
	h.shows("2 pages", "1 / 2", "100%", "Download")
	h.settle()
	h.snapshot("preview-pdf")

	h.click("Next page")
	h.shows("2 / 2")
	h.click("Zoom in")
	h.shows("125%")
	h.click("Reset zoom")
	h.shows("100%")

	w, ht := h.width, h.height
	h.resize(480, 360)
	h.settle()
	h.snapshot("preview-pdf-narrow")
	h.resize(w, ht)
	h.settle()

	h.click("Back to tree")
	if gp.fileView.Preview != nil {
		t.Error("closed PDF preview stayed in memory")
	}
	h.click("corrupt.pdf")
	if got := ui.Untrack(gp.fileViewState); got != "card" {
		t.Errorf("corrupt.pdf state = %q, want card", got)
	}
	h.shows("PDF document", "could not be read", "Download")

	h.click("Back to tree")
	h.click("huge.pdf")
	if got := ui.Untrack(gp.fileViewState); got != "card" {
		t.Errorf("huge.pdf state = %q, want card", got)
	}
	h.shows("PDF document", "Too large", "Download")
}

func TestMermaidFilePreviewTogglesSourceAndFallsBack(t *testing.T) {
	diagramSrc := "flowchart LR\n  A[Client] --> B[Server]\n  B --> C[PDFium]\n"
	files := map[string][]byte{
		"arch.mmd":     []byte(diagramSrc),
		"bad.mermaid":  []byte("not a valid diagram %%%"),
		"long.mermaid": []byte(strings.Repeat("A-->B\n", 9000)),
	}
	h, gp := openFiles(t, files, "arch.mmd")
	if got := ui.Untrack(gp.fileViewState); got != "mermaid" {
		t.Fatalf("arch.mmd state = %q, want mermaid", got)
	}
	h.shows("Mermaid diagram", "View as: Preview", "Open larger")
	h.snapshot("preview-mermaid")

	h.filter("View as", "Source")
	if got := ui.Untrack(gp.fileViewState); got != "text" || gp.fileEditorText != diagramSrc {
		t.Errorf("source toggle state=%q text=%q", got, gp.fileEditorText)
	}
	h.filter("View as", "Preview")
	if got := ui.Untrack(gp.fileViewState); got != "mermaid" {
		t.Errorf("back to preview state=%q", got)
	}

	h.click("Back to tree")
	h.click("bad.mermaid")
	if got := ui.Untrack(gp.fileViewState); got != "text" {
		t.Errorf("bad.mermaid state = %q, want text", got)
	}
	h.shows("Could not draw the diagram")

	h.click("Back to tree")
	h.click("long.mermaid")
	if got := ui.Untrack(gp.fileViewState); got != "text" {
		t.Errorf("long.mermaid state = %q, want text", got)
	}
	h.shows("Too long")
}

func TestOfficePreviewsRenderInlineAndHandleBadFiles(t *testing.T) {
	files := map[string][]byte{
		"budget.xlsx":    makeSampleXLSX(),
		"plan.docx":      makeSampleDOCX(),
		"encrypted.docx": {0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1},
		"broken.xlsx":    []byte("not a zip"),
		"slides.pptx":    []byte("PK\x03\x04"),
	}
	h, gp := openFiles(t, files, "budget.xlsx")
	if got := ui.Untrack(gp.fileViewState); got != "table" {
		t.Fatalf("budget.xlsx state = %q, want table", got)
	}
	h.shows("Revenue", "Sheet: Revenue", "Quarter", "Q1", "1200", "TRUE", "2 rows × 3 columns")
	h.snapshot("preview-xlsx")

	h.filter("Sheet", "Notes")
	h.shows("Topic", "Owner", "Billing", "Maya", "1 row × 3 columns")

	h.click("Back to tree")
	h.click("plan.docx")
	if got := ui.Untrack(gp.fileViewState); got != "markdown" {
		t.Fatalf("plan.docx state = %q, want markdown", got)
	}
	h.shows("Release Plan", "native previews", "PDF pages via PDFium", "Format", "Inline", "Download")
	h.snapshot("preview-docx")

	h.click("Back to tree")
	h.click("encrypted.docx")
	if got := ui.Untrack(gp.fileViewState); got != "card" {
		t.Errorf("encrypted.docx state = %q, want card", got)
	}
	h.shows("Word document", "password", "Download")

	h.click("Back to tree")
	h.click("broken.xlsx")
	if got := ui.Untrack(gp.fileViewState); got != "card" {
		t.Errorf("broken.xlsx state = %q, want card", got)
	}
	h.shows("Spreadsheet", "could not be read", "Download")

	h.click("Back to tree")
	h.click("slides.pptx")
	if got := ui.Untrack(gp.fileViewState); got != "card" {
		t.Errorf("slides.pptx state = %q, want card", got)
	}
	h.shows("Presentation", "Download")
}
