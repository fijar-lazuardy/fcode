package app

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

const (
	maxOfficeXMLBytes = 16 << 20 // guard against zip bombs in one XML part
	maxXLSXSheets     = 50
	maxDocxTableRows  = 500
)

var (
	errOfficeEncrypted = errors.New("This document requires a password.")
	errOfficeInvalid   = errors.New("This document could not be read.")
	errOfficeTooLarge  = errors.New("This document is too large to show here.")
	errOfficeEmpty     = errors.New("This document has no text to show.")
)

// tableSheet is one worksheet of an .xlsx file.
type tableSheet struct {
	name   string
	info   string
	note   string
	header []string
	rows   []tableRow
}

func officePreview(ext string, data []byte) (*filePreview, error) {
	// Encrypted OOXML files are wrapped in an OLE2 compound container.
	if bytes.HasPrefix(data, []byte{0xD0, 0xCF, 0x11, 0xE0}) {
		return nil, errOfficeEncrypted
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errOfficeInvalid
	}
	switch ext {
	case ".xlsx":
		return xlsxPreview(zr, int64(len(data)))
	case ".docx":
		return docxPreview(zr, int64(len(data)))
	}
	return nil, errOfficeInvalid
}

func readZipXML(zr *zip.Reader, name string) ([]byte, error) {
	var found *zip.File
	norm := path.Clean(strings.ReplaceAll(name, "\\", "/"))
	for _, f := range zr.File {
		cand := path.Clean(strings.ReplaceAll(f.Name, "\\", "/"))
		if cand == norm {
			found = f
			break
		}
		if found == nil && strings.EqualFold(cand, norm) {
			found = f
		}
	}
	if found == nil {
		return nil, errOfficeInvalid
	}
	if found.Flags&1 != 0 {
		return nil, errOfficeEncrypted
	}
	rc, err := found.Open()
	if err != nil {
		return nil, errOfficeInvalid
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, maxOfficeXMLBytes+1))
	if err != nil {
		return nil, errOfficeInvalid
	}
	if len(b) > maxOfficeXMLBytes {
		return nil, errOfficeTooLarge
	}
	return b, nil
}

// --- XLSX ---

func xlsxPreview(zr *zip.Reader, size int64) (*filePreview, error) {
	shared := parseSharedStrings(zr)
	targets := parseWorkbookSheets(zr)
	if len(targets) == 0 {
		return nil, errOfficeInvalid
	}
	var sheets []tableSheet
	truncated := len(targets) > maxXLSXSheets
	if truncated {
		targets = targets[:maxXLSXSheets]
	}
	for _, target := range targets {
		data, err := readZipXML(zr, target.path)
		if err != nil {
			if errors.Is(err, errOfficeEncrypted) || errors.Is(err, errOfficeTooLarge) {
				return nil, err
			}
			continue
		}
		sheet, err := parseWorksheet(target.name, data, shared)
		if err != nil {
			continue
		}
		sheets = append(sheets, sheet)
	}
	if len(sheets) == 0 {
		return nil, errOfficeInvalid
	}
	if truncated && sheets[0].note == "" {
		sheets[0].note = fmt.Sprintf("Only the first %d sheets show.", maxXLSXSheets)
	}
	return &filePreview{
		kind:     showsTable,
		info:     fmt.Sprintf("%s · %s", byteSize(size), sheets[0].info),
		note:     sheets[0].note,
		header:   sheets[0].header,
		rows:     sheets[0].rows,
		sheets:   sheets,
		sheetIdx: ui.NewSignal(0),
	}, nil
}

type sheetTarget struct{ name, path string }

func parseWorkbookSheets(zr *zip.Reader) []sheetTarget {
	wbData, err := readZipXML(zr, "xl/workbook.xml")
	if err != nil {
		return nil
	}
	rels := map[string]string{}
	if relData, err := readZipXML(zr, "xl/_rels/workbook.xml.rels"); err == nil {
		var doc struct {
			Relationships []struct {
				ID     string `xml:"Id,attr"`
				Target string `xml:"Target,attr"`
			} `xml:"Relationship"`
		}
		if xml.Unmarshal(relData, &doc) == nil {
			for _, rel := range doc.Relationships {
				t := strings.ReplaceAll(rel.Target, "\\", "/")
				if strings.HasPrefix(t, "/") {
					t = strings.TrimPrefix(t, "/")
				} else {
					t = path.Clean("xl/" + t)
				}
				rels[rel.ID] = t
			}
		}
	}
	var wb struct {
		Sheets []struct {
			Name string `xml:"name,attr"`
			RID  string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	if xml.Unmarshal(wbData, &wb) != nil {
		return nil
	}
	var out []sheetTarget
	for i, sh := range wb.Sheets {
		p := rels[sh.RID]
		if p == "" {
			p = fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1)
		}
		out = append(out, sheetTarget{name: firstNonEmpty(sh.Name, fmt.Sprintf("Sheet %d", i+1)), path: p})
	}
	return out
}

func parseSharedStrings(zr *zip.Reader) []string {
	data, err := readZipXML(zr, "xl/sharedStrings.xml")
	if err != nil {
		return nil
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	var out []string
	var buf strings.Builder
	inSI, inT, skipDepth := false, false, 0
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "si":
				inSI = true
				buf.Reset()
			case "rPh":
				if inSI {
					skipDepth++
				}
			case "t":
				if inSI && skipDepth == 0 {
					inT = true
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "si":
				if inSI {
					out = append(out, buf.String())
					inSI = false
				}
			case "rPh":
				if skipDepth > 0 {
					skipDepth--
				}
			case "t":
				inT = false
			}
		case xml.CharData:
			if inT && skipDepth == 0 {
				buf.Write(t)
			}
		}
	}
	return out
}

func parseWorksheet(name string, data []byte, shared []string) (tableSheet, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var rows []tableRow
	var cur []string
	var val strings.Builder
	var cellType string
	colIdx, columns, total, cells := 0, 0, 0, 0
	inRow, inCell, inV, inT, skipDepth := false, false, false, false, 0
	hasData := false

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return tableSheet{}, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "row":
				inRow = true
				cur = nil
				colIdx = 0
				hasData = false
			case "c":
				if !inRow {
					continue
				}
				inCell = true
				cellType = ""
				val.Reset()
				refCol := -1
				for _, attr := range t.Attr {
					switch attr.Name.Local {
					case "t":
						cellType = attr.Value
					case "r":
						refCol = cellRefCol(attr.Value)
					}
				}
				if refCol >= 0 {
					colIdx = refCol
				}
			case "rPh":
				if inCell {
					skipDepth++
				}
			case "v":
				if inCell && skipDepth == 0 {
					inV = true
				}
			case "t":
				if inCell && cellType == "inlineStr" && skipDepth == 0 {
					inT = true
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "rPh":
				if skipDepth > 0 {
					skipDepth--
				}
			case "v":
				inV = false
			case "t":
				inT = false
			case "c":
				if !inCell {
					continue
				}
				inCell = false
				text := resolveXLSXCell(cellType, val.String(), shared)
				if text != "" {
					hasData = true
				}
				columns = max(columns, colIdx+1)
				if colIdx < maxTableColumns && len(rows) <= maxTableRows && cells < maxTableCells {
					for len(cur) <= colIdx {
						cur = append(cur, "")
					}
					cur[colIdx] = cellText(text)
				}
				colIdx++
			case "row":
				if !inRow {
					continue
				}
				inRow = false
				if !hasData && len(rows) == 0 {
					continue // skip leading blank rows
				}
				total++
				if len(rows) <= maxTableRows && cells < maxTableCells {
					cells += len(cur)
					rows = append(rows, tableRow{n: len(rows), cells: cur})
				}
			}
		case xml.CharData:
			if (inV || inT) && skipDepth == 0 {
				val.Write(t)
			}
		}
	}
	if len(rows) == 0 {
		return tableSheet{name: name, info: "0 rows", note: "This sheet has no rows."}, nil
	}
	var notes []string
	if len(rows) < total {
		notes = append(notes, fmt.Sprintf("Only the first %d of %d rows show.", len(rows)-1, total-1))
	}
	if columns > maxTableColumns {
		notes = append(notes, fmt.Sprintf("Only the first %d of %d columns show.", maxTableColumns, columns))
	}
	header := make([]string, min(columns, maxTableColumns))
	copy(header, rows[0].cells)
	return tableSheet{
		name:   name,
		info:   fmt.Sprintf("%d row%s × %d column%s", total-1, plural(total-1), columns, plural(columns)),
		note:   strings.Join(notes, " "),
		header: header,
		rows:   rows[1:],
	}, nil
}

func resolveXLSXCell(cellType, raw string, shared []string) string {
	switch cellType {
	case "s":
		idx, err := strconv.Atoi(strings.TrimSpace(raw))
		if err == nil && idx >= 0 && idx < len(shared) {
			return shared[idx]
		}
		return ""
	case "b":
		if strings.TrimSpace(raw) == "1" {
			return "TRUE"
		}
		return "FALSE"
	default:
		return raw
	}
}

func cellRefCol(ref string) int {
	col := 0
	found := false
	for i := range len(ref) {
		ch := ref[i]
		if ch >= 'A' && ch <= 'Z' {
			col = col*26 + int(ch-'A'+1)
			found = true
		} else if ch >= 'a' && ch <= 'z' {
			col = col*26 + int(ch-'a'+1)
			found = true
		} else {
			break
		}
	}
	if !found {
		return -1
	}
	return col - 1
}

// --- DOCX ---

func docxPreview(zr *zip.Reader, size int64) (*filePreview, error) {
	data, err := readZipXML(zr, "word/document.xml")
	if err != nil {
		return nil, err
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	var out strings.Builder
	truncated := false
	addBlock := func(block string) {
		block = strings.TrimSpace(block)
		if block == "" || truncated {
			return
		}
		if out.Len() > 0 {
			out.WriteString("\n\n")
		}
		if out.Len()+len(block) > maxMarkdownBytes {
			remain := maxMarkdownBytes - out.Len()
			if remain > 0 {
				out.WriteString(strings.ToValidUTF8(block[:remain], ""))
			}
			truncated = true
			return
		}
		out.WriteString(block)
	}

	inBody := false
	for !truncated {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errOfficeInvalid
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			if ee, ok := tok.(xml.EndElement); ok && ee.Name.Local == "body" {
				break
			}
			continue
		}
		if se.Name.Local == "body" {
			inBody = true
			continue
		}
		if !inBody {
			continue
		}
		switch se.Name.Local {
		case "p":
			addBlock(parseDocxParagraph(dec, true))
		case "tbl":
			addBlock(parseDocxTable(dec))
		}
	}
	text := strings.TrimSpace(out.String())
	if text == "" {
		return nil, errOfficeEmpty
	}
	note := ""
	if truncated {
		note = "Only the first part shows."
	}
	return &filePreview{
		kind: showsMarkdown,
		info: "Word document · " + byteSize(size),
		note: note,
		text: text,
	}, nil
}

func parseDocxParagraph(dec *xml.Decoder, markdown bool) string {
	var buf strings.Builder
	var runText strings.Builder
	heading := 0
	isList := false
	inRun, inText, bold, italic := false, false, false, false
	delDepth := 0
	depth := 1
	flushRun := func() {
		if runText.Len() == 0 {
			return
		}
		raw := runText.String()
		runText.Reset()
		if !markdown || heading > 0 || (!bold && !italic) {
			buf.WriteString(raw)
			return
		}
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			buf.WriteString(raw)
			return
		}
		start := strings.Index(raw, trimmed)
		end := start + len(trimmed)
		buf.WriteString(raw[:start])
		switch {
		case bold && italic:
			buf.WriteString("***" + trimmed + "***")
		case bold:
			buf.WriteString("**" + trimmed + "**")
		default:
			buf.WriteString("*" + trimmed + "*")
		}
		buf.WriteString(raw[end:])
	}

	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "del":
				delDepth++
			case "pStyle":
				if v := attrVal(t.Attr, "val"); v != "" {
					heading = docxHeadingLevel(v)
				}
			case "numPr":
				isList = true
			case "r":
				if delDepth == 0 {
					inRun, bold, italic = true, false, false
					runText.Reset()
				}
			case "b":
				if inRun && docxToggleOn(t.Attr) {
					bold = true
				}
			case "i":
				if inRun && docxToggleOn(t.Attr) {
					italic = true
				}
			case "t":
				if inRun && delDepth == 0 {
					inText = true
				}
			case "tab":
				if inRun && delDepth == 0 {
					runText.WriteByte(' ')
				}
			case "br":
				if inRun && delDepth == 0 {
					if markdown {
						runText.WriteString("  \n")
					} else {
						runText.WriteByte(' ')
					}
				}
			}
		case xml.EndElement:
			depth--
			switch t.Name.Local {
			case "del":
				if delDepth > 0 {
					delDepth--
				}
			case "t":
				inText = false
			case "r":
				if inRun {
					flushRun()
					inRun = false
				}
			}
		case xml.CharData:
			if inText && delDepth == 0 {
				runText.Write(t)
			}
		}
	}
	flushRun()
	line := strings.TrimSpace(buf.String())
	if line == "" {
		return ""
	}
	if !markdown {
		return line
	}
	if heading > 0 {
		return strings.Repeat("#", heading) + " " + line
	}
	if isList {
		return "- " + line
	}
	return line
}

func parseDocxTable(dec *xml.Decoder) string {
	var rows [][]string
	cols := 0
	depth := 1
	var curRow []string
	var curCell []string
	inRow, inCell := false, false
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "tr":
				inRow = true
				curRow = nil
			case "tc":
				if inRow {
					inCell = true
					curCell = nil
				}
			case "p":
				if inCell {
					depth-- // parseDocxParagraph consumes the closing </w:p>
					if p := parseDocxParagraph(dec, false); p != "" {
						curCell = append(curCell, p)
					}
				}
			}
		case xml.EndElement:
			depth--
			switch t.Name.Local {
			case "tc":
				if inCell {
					inCell = false
					if len(curRow) < maxTableColumns {
						cell := strings.ReplaceAll(strings.Join(curCell, " "), "|", `\|`)
						cell = strings.Join(strings.Fields(cell), " ")
						curRow = append(curRow, cell)
					}
				}
			case "tr":
				if inRow {
					inRow = false
					if len(rows) < maxDocxTableRows && len(curRow) > 0 {
						cols = max(cols, len(curRow))
						rows = append(rows, curRow)
					}
				}
			}
		}
	}
	if len(rows) == 0 || cols == 0 {
		return ""
	}
	var b strings.Builder
	writeRow := func(cells []string) {
		b.WriteByte('|')
		for i := range cols {
			v := ""
			if i < len(cells) {
				v = cells[i]
			}
			b.WriteByte(' ')
			b.WriteString(v)
			b.WriteString(" |")
		}
		b.WriteByte('\n')
	}
	writeRow(rows[0])
	b.WriteByte('|')
	for range cols {
		b.WriteString(" --- |")
	}
	b.WriteByte('\n')
	for _, r := range rows[1:] {
		writeRow(r)
	}
	return strings.TrimRight(b.String(), "\n")
}

func docxHeadingLevel(style string) int {
	low := strings.ToLower(style)
	switch low {
	case "title":
		return 1
	case "subtitle":
		return 2
	}
	if strings.HasPrefix(low, "heading") {
		n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(low, "heading")))
		if err == nil && n >= 1 && n <= 6 {
			return n
		}
	}
	return 0
}

func docxToggleOn(attrs []xml.Attr) bool {
	v := strings.ToLower(attrVal(attrs, "val"))
	return v != "0" && v != "false" && v != "none" && v != "off"
}

func attrVal(attrs []xml.Attr, name string) string {
	for _, a := range attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}
