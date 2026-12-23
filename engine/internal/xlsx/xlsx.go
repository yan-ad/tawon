package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"strconv"
	"strings"
)

const (
	nsSpreadsheetML = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	nsRelDoc        = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	nsRelPackage    = "http://schemas.openxmlformats.org/package/2006/relationships"
	nsContentTypes  = "http://schemas.openxmlformats.org/package/2006/content-types"
)

// WriteSheet writes a single-sheet OOXML .xlsx workbook to w using only the Go standard library.
func WriteSheet(w io.Writer, sheetName string, headers []string, rows [][]any) error {
	sheetName = sanitizeSheetName(sheetName)

	zw := zip.NewWriter(w)
	writeFile := func(name, content string) error {
		fw, err := zw.Create(name)
		if err != nil {
			return fmt.Errorf("create zip entry %s: %w", name, err)
		}
		_, err = io.WriteString(fw, content)
		return err
	}

	if err := writeFile("[Content_Types].xml", contentTypesXML); err != nil {
		_ = zw.Close()
		return err
	}
	if err := writeFile("_rels/.rels", rootRelsXML); err != nil {
		_ = zw.Close()
		return err
	}
	if err := writeFile("xl/_rels/workbook.xml.rels", workbookRelsXML); err != nil {
		_ = zw.Close()
		return err
	}
	if err := writeFile("xl/styles.xml", stylesXML); err != nil {
		_ = zw.Close()
		return err
	}
	if err := writeFile("xl/workbook.xml", buildWorkbookXML(sheetName)); err != nil {
		_ = zw.Close()
		return err
	}

	fw, err := zw.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		_ = zw.Close()
		return fmt.Errorf("create sheet1.xml: %w", err)
	}
	if err := writeWorksheetXML(fw, headers, rows); err != nil {
		_ = zw.Close()
		return err
	}
	return zw.Close()
}

// WriteSheetFile writes a single-sheet .xlsx workbook directly to disk.
func WriteSheetFile(filePath, sheetName string, headers []string, rows [][]any) error {
	f, err := os.Create(filePath)
	if err != nil {
		return fmt.Errorf("create xlsx %q: %w", filePath, err)
	}
	if err := WriteSheet(f, sheetName, headers, rows); err != nil {
		_ = f.Close()
		_ = os.Remove(filePath)
		return err
	}
	return f.Close()
}

// ReadSheet reads a worksheet from an .xlsx file (0-based sheetIndex).
// It returns all rows (each cell formatted as string) and the workbook's sheet names.
func ReadSheet(filePath string, sheetIndex int) ([][]string, []string, error) {
	zr, err := zip.OpenReader(filePath)
	if err != nil {
		return nil, nil, fmt.Errorf("open xlsx %q: %w", filePath, err)
	}
	defer zr.Close()

	files := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		files[strings.TrimPrefix(path.Clean(f.Name), "/")] = f
	}

	sharedStrings, err := parseSharedStrings(files["xl/sharedStrings.xml"])
	if err != nil {
		return nil, nil, fmt.Errorf("parse sharedStrings: %w", err)
	}

	sheetNames, sheetPaths := resolveSheets(files)
	if len(sheetPaths) == 0 {
		return nil, nil, fmt.Errorf("no worksheets found in %q", filePath)
	}
	if sheetIndex < 0 || sheetIndex >= len(sheetPaths) {
		sheetIndex = 0
	}

	sheetFile, ok := files[sheetPaths[sheetIndex]]
	if !ok {
		return nil, sheetNames, fmt.Errorf("worksheet %q missing from archive", sheetPaths[sheetIndex])
	}
	rows, err := parseWorksheet(sheetFile, sharedStrings)
	if err != nil {
		return nil, sheetNames, err
	}
	return rows, sheetNames, nil
}

// ColumnIndexToName converts a 0-based column index to an Excel column name (0 -> A, 25 -> Z, 26 -> AA).
func ColumnIndexToName(idx int) string {
	var buf [8]byte
	pos := len(buf)
	n := idx + 1
	for n > 0 {
		n--
		pos--
		buf[pos] = byte('A' + (n % 26))
		n /= 26
	}
	return string(buf[pos:])
}

// CellRefToColIndex extracts the 0-based column index from a cell reference such as "C12" -> 2.
func CellRefToColIndex(ref string) int {
	col := 0
	found := false
	for i := 0; i < len(ref); i++ {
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

func sanitizeSheetName(name string) string {
	name = strings.TrimSpace(name)
	replacer := strings.NewReplacer(":", "_", "\\", "_", "/", "_", "?", "_", "*", "_", "[", "_", "]", "_")
	name = replacer.Replace(name)
	if name == "" {
		name = "Sheet1"
	}
	if len(name) > 31 {
		name = name[:31]
	}
	return name
}

func buildWorkbookXML(sheetName string) string {
	var b bytes.Buffer
	b.WriteString(xml.Header)
	b.WriteString(`<workbook xmlns="` + nsSpreadsheetML + `" xmlns:r="` + nsRelDoc + `"><sheets><sheet name="`)
	_ = xml.EscapeText(&b, []byte(sheetName))
	b.WriteString(`" sheetId="1" r:id="rId1"/></sheets></workbook>`)
	return b.String()
}

func writeWorksheetXML(w io.Writer, headers []string, rows [][]any) error {
	var b strings.Builder
	b.WriteString(xml.Header)
	b.WriteString(`<worksheet xmlns="` + nsSpreadsheetML + `"><sheetData>`)

	rowNum := 1
	if len(headers) > 0 {
		fmt.Fprintf(&b, `<row r="%d">`, rowNum)
		for ci, h := range headers {
			ref := ColumnIndexToName(ci) + strconv.Itoa(rowNum)
			writeInlineStringCell(&b, ref, 1, h)
		}
		b.WriteString(`</row>`)
		rowNum++
	}

	if _, err := io.WriteString(w, b.String()); err != nil {
		return err
	}

	for _, row := range rows {
		b.Reset()
		fmt.Fprintf(&b, `<row r="%d">`, rowNum)
		for ci, val := range row {
			if val == nil {
				continue
			}
			ref := ColumnIndexToName(ci) + strconv.Itoa(rowNum)
			writeCell(&b, ref, val)
		}
		b.WriteString(`</row>`)
		if _, err := io.WriteString(w, b.String()); err != nil {
			return err
		}
		rowNum++
	}

	_, err := io.WriteString(w, `</sheetData></worksheet>`)
	return err
}

func writeCell(b *strings.Builder, ref string, val any) {
	switch v := val.(type) {
	case bool:
		b.WriteString(`<c r="`)
		b.WriteString(ref)
		b.WriteString(`" t="b"><v>`)
		if v {
			b.WriteByte('1')
		} else {
			b.WriteByte('0')
		}
		b.WriteString(`</v></c>`)
	case int:
		writeNumberCell(b, ref, strconv.Itoa(v))
	case int8:
		writeNumberCell(b, ref, strconv.FormatInt(int64(v), 10))
	case int16:
		writeNumberCell(b, ref, strconv.FormatInt(int64(v), 10))
	case int32:
		writeNumberCell(b, ref, strconv.FormatInt(int64(v), 10))
	case int64:
		writeNumberCell(b, ref, strconv.FormatInt(v, 10))
	case uint:
		writeNumberCell(b, ref, strconv.FormatUint(uint64(v), 10))
	case uint32:
		writeNumberCell(b, ref, strconv.FormatUint(uint64(v), 10))
	case uint64:
		writeNumberCell(b, ref, strconv.FormatUint(v, 10))
	case float32:
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			writeInlineStringCell(b, ref, 0, strconv.FormatFloat(float64(v), 'g', -1, 32))
		} else {
			writeNumberCell(b, ref, strconv.FormatFloat(float64(v), 'g', -1, 32))
		}
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			writeInlineStringCell(b, ref, 0, strconv.FormatFloat(v, 'g', -1, 64))
		} else {
			writeNumberCell(b, ref, strconv.FormatFloat(v, 'g', -1, 64))
		}
	case string:
		writeInlineStringCell(b, ref, 0, v)
	default:
		writeInlineStringCell(b, ref, 0, fmt.Sprint(v))
	}
}

func writeNumberCell(b *strings.Builder, ref, numStr string) {
	b.WriteString(`<c r="`)
	b.WriteString(ref)
	b.WriteString(`" t="n"><v>`)
	b.WriteString(numStr)
	b.WriteString(`</v></c>`)
}

func writeInlineStringCell(b *strings.Builder, ref string, styleIdx int, s string) {
	b.WriteString(`<c r="`)
	b.WriteString(ref)
	if styleIdx > 0 {
		fmt.Fprintf(b, `" s="%d`, styleIdx)
	}
	b.WriteString(`" t="inlineStr"><is><t xml:space="preserve">`)
	var esc bytes.Buffer
	_ = xml.EscapeText(&esc, []byte(stripInvalidXMLChars(s)))
	b.Write(esc.Bytes())
	b.WriteString(`</t></is></c>`)
}

func stripInvalidXMLChars(s string) string {
	return strings.Map(func(r rune) rune {
		if r == 0x09 || r == 0x0A || r == 0x0D || (r >= 0x20 && r <= 0xD7FF) || (r >= 0xE000 && r <= 0xFFFD) || (r >= 0x10000 && r <= 0x10FFFF) {
			return r
		}
		return -1
	}, s)
}

func parseSharedStrings(f *zip.File) ([]string, error) {
	if f == nil {
		return nil, nil
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	type sst struct {
		SI []struct {
			T string `xml:"t"`
			R []struct {
				T string `xml:"t"`
			} `xml:"r"`
		} `xml:"si"`
	}
	var doc sst
	if err := xml.NewDecoder(rc).Decode(&doc); err != nil {
		return nil, err
	}
	out := make([]string, len(doc.SI))
	for i, item := range doc.SI {
		if len(item.R) > 0 {
			var sb strings.Builder
			for _, run := range item.R {
				sb.WriteString(run.T)
			}
			out[i] = sb.String()
		} else {
			out[i] = item.T
		}
	}
	return out, nil
}

func resolveSheets(files map[string]*zip.File) ([]string, []string) {
	relTargets := map[string]string{}
	if relFile, ok := files["xl/_rels/workbook.xml.rels"]; ok {
		if rc, err := relFile.Open(); err == nil {
			type relsDoc struct {
				Rels []struct {
					ID     string `xml:"Id,attr"`
					Target string `xml:"Target,attr"`
				} `xml:"Relationship"`
			}
			var rdoc relsDoc
			if xml.NewDecoder(rc).Decode(&rdoc) == nil {
				for _, rel := range rdoc.Rels {
					target := strings.TrimPrefix(rel.Target, "/")
					if !strings.HasPrefix(target, "xl/") {
						target = path.Clean("xl/" + target)
					}
					relTargets[rel.ID] = target
				}
			}
			_ = rc.Close()
		}
	}

	var names, paths []string
	if wbFile, ok := files["xl/workbook.xml"]; ok {
		if rc, err := wbFile.Open(); err == nil {
			type wbDoc struct {
				Sheets []struct {
					Name string `xml:"name,attr"`
					RID  string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
				} `xml:"sheets>sheet"`
			}
			var wb wbDoc
			if xml.NewDecoder(rc).Decode(&wb) == nil {
				for idx, sh := range wb.Sheets {
					target := relTargets[sh.RID]
					if target == "" {
						target = fmt.Sprintf("xl/worksheets/sheet%d.xml", idx+1)
					}
					if _, exists := files[target]; exists {
						names = append(names, sh.Name)
						paths = append(paths, target)
					}
				}
			}
			_ = rc.Close()
		}
	}
	if len(paths) == 0 {
		if _, ok := files["xl/worksheets/sheet1.xml"]; ok {
			return []string{"Sheet1"}, []string{"xl/worksheets/sheet1.xml"}
		}
	}
	return names, paths
}

func parseWorksheet(f *zip.File, sharedStrings []string) ([][]string, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	type xmlCell struct {
		Ref string `xml:"r,attr"`
		Typ string `xml:"t,attr"`
		V   string `xml:"v"`
		IS  struct {
			T string `xml:"t"`
			R []struct {
				T string `xml:"t"`
			} `xml:"r"`
		} `xml:"is"`
	}
	type xmlRow struct {
		Cells []xmlCell `xml:"c"`
	}
	type xmlSheet struct {
		Rows []xmlRow `xml:"sheetData>row"`
	}

	var sheet xmlSheet
	if err := xml.NewDecoder(rc).Decode(&sheet); err != nil {
		return nil, fmt.Errorf("decode worksheet xml: %w", err)
	}

	maxCols := 0
	rawRows := make([][]string, 0, len(sheet.Rows))
	for _, r := range sheet.Rows {
		rowSlice := make([]string, 0, len(r.Cells))
		for ci, c := range r.Cells {
			colIdx := CellRefToColIndex(c.Ref)
			if colIdx < 0 {
				colIdx = ci
			}
			for len(rowSlice) <= colIdx {
				rowSlice = append(rowSlice, "")
			}
			var val string
			switch c.Typ {
			case "s":
				if idx, err := strconv.Atoi(strings.TrimSpace(c.V)); err == nil && idx >= 0 && idx < len(sharedStrings) {
					val = sharedStrings[idx]
				}
			case "inlineStr":
				if len(c.IS.R) > 0 {
					var sb strings.Builder
					for _, run := range c.IS.R {
						sb.WriteString(run.T)
					}
					val = sb.String()
				} else {
					val = c.IS.T
				}
			case "b":
				if strings.TrimSpace(c.V) == "1" {
					val = "true"
				} else {
					val = "false"
				}
			default:
				val = c.V
			}
			rowSlice[colIdx] = val
		}
		if len(rowSlice) > maxCols {
			maxCols = len(rowSlice)
		}
		rawRows = append(rawRows, rowSlice)
	}

	for i := range rawRows {
		for len(rawRows[i]) < maxCols {
			rawRows[i] = append(rawRows[i], "")
		}
	}
	return rawRows, nil
}

const contentTypesXML = xml.Header + `<Types xmlns="` + nsContentTypes + `">` +
	`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
	`<Default Extension="xml" ContentType="application/xml"/>` +
	`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
	`<Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>` +
	`<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>` +
	`</Types>`

const rootRelsXML = xml.Header + `<Relationships xmlns="` + nsRelPackage + `">` +
	`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>` +
	`</Relationships>`

const workbookRelsXML = xml.Header + `<Relationships xmlns="` + nsRelPackage + `">` +
	`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>` +
	`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>` +
	`</Relationships>`

const stylesXML = xml.Header + `<styleSheet xmlns="` + nsSpreadsheetML + `">` +
	`<fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts>` +
	`<fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills>` +
	`<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>` +
	`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
	`<cellXfs count="2"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="0" fontId="1" fillId="0" borderId="0" xfId="0" applyFont="1"/></cellXfs>` +
	`</styleSheet>`
