package docx

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"path"
	"strconv"
	"strings"
)

type ParsedDocument struct {
	BodyHTML       string
	TitleHint      string
	DocNoHint      string
	RelatedSOPHint string
	RevHint        string
	Supersedes     string
	EffectiveDate  string
}

// ParseToHTML parses an official NKB .docx file into clean semantic HTML
// preserving paragraphs, bold/italic/underline formatting, alignment, indentation,
// tables (with colSpan/vMerge), and embedded images.
func ParseToHTML(data []byte) (*ParsedDocument, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, ErrInvalidDocx
	}

	files := make(map[string][]byte)
	for _, f := range zr.File {
		b, err := readZipFile(f, 15<<20)
		if err == nil {
			files[f.Name] = b
		}
	}

	docXML, ok := files["word/document.xml"]
	if !ok {
		return nil, ErrInvalidDocx
	}

	rels := parseRels(files["word/_rels/document.xml.rels"])
	bodyHTML, err := convertBodyXML(docXML, rels, files)
	if err != nil {
		return nil, err
	}

	parsed := &ParsedDocument{BodyHTML: bodyHTML}
	if hdr, ok := files["word/header1.xml"]; ok {
		extractHeaderHints(hdr, parsed)
	}
	return parsed, nil
}

type relEntry struct {
	ID     string `xml:"Id,attr"`
	Target string `xml:"Target,attr"`
}

func parseRels(raw []byte) map[string]string {
	out := make(map[string]string)
	if len(raw) == 0 {
		return out
	}
	var doc struct {
		Rels []relEntry `xml:"Relationship"`
	}
	if err := xml.Unmarshal(raw, &doc); err == nil {
		for _, r := range doc.Rels {
			out[r.ID] = r.Target
		}
	}
	return out
}

func convertBodyXML(docXML []byte, rels map[string]string, files map[string][]byte) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader(docXML))
	var out strings.Builder

	inBody := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("parse document.xml: %w", err)
		}

		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "body" {
				inBody = true
				continue
			}
			if !inBody {
				continue
			}
			switch t.Name.Local {
			case "p":
				pHTML, err := decodeParagraph(dec, rels, files)
				if err != nil {
					return "", err
				}
				out.WriteString(pHTML)
			case "tbl":
				tHTML, err := decodeTable(dec, rels, files)
				if err != nil {
					return "", err
				}
				out.WriteString(tHTML)
			}
		case xml.EndElement:
			if t.Name.Local == "body" {
				inBody = false
			}
		}
	}

	return out.String(), nil
}

func decodeParagraph(dec *xml.Decoder, rels map[string]string, files map[string][]byte) (string, error) {
	var align string
	var leftIndentPx int
	var isHeading bool
	var content strings.Builder

	// Track nested depth inside <w:p>
	depth := 1
	inRun := false
	runBold := false
	runItalic := false
	runUnderline := false
	runColor := ""

	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "pStyle":
				for _, a := range t.Attr {
					if a.Name.Local == "val" && strings.HasPrefix(strings.ToLower(a.Value), "heading") {
						isHeading = true
					}
				}
			case "jc":
				for _, a := range t.Attr {
					if a.Name.Local == "val" {
						switch a.Value {
						case "center":
							align = "center"
						case "right":
							align = "right"
						case "both", "justify":
							align = "justify"
						}
					}
				}
			case "ind":
				for _, a := range t.Attr {
					if a.Name.Local == "left" {
						if twips, err := strconv.Atoi(a.Value); err == nil && twips > 0 {
							// 1 twip = 1/20 pt, approx twips / 15 px
							leftIndentPx = twips / 18
							if leftIndentPx > 180 {
								leftIndentPx = 180
							}
						}
					}
				}
			case "r":
				inRun = true
				runBold = false
				runItalic = false
				runUnderline = false
				runColor = ""
			case "b":
				if inRun && !attrFalse(t.Attr) {
					runBold = true
				}
			case "i":
				if inRun && !attrFalse(t.Attr) {
					runItalic = true
				}
			case "u":
				if inRun && !attrNone(t.Attr) {
					runUnderline = true
				}
			case "color":
				if inRun {
					for _, a := range t.Attr {
						if a.Name.Local == "val" && a.Value != "auto" && len(a.Value) == 6 {
							runColor = "#" + a.Value
						}
					}
				}
			case "br":
				content.WriteString("<br/>")
			case "tab":
				content.WriteString("&nbsp;&nbsp;&nbsp;&nbsp;")
			case "blip":
				// Embedded image inside document body
				for _, a := range t.Attr {
					if a.Name.Local == "embed" {
						if target, ok := rels[a.Value]; ok {
							imgPath := path.Clean("word/" + strings.TrimPrefix(target, "/"))
							if imgBytes, ok := files[imgPath]; ok {
								mime := guessImageMime(imgPath)
								b64 := base64.StdEncoding.EncodeToString(imgBytes)
								content.WriteString(fmt.Sprintf(`<img src="data:%s;base64,%s" class="sop-inline-img"/>`, mime, b64))
							}
						}
					}
				}
			case "t":
				var txt string
				if err := dec.DecodeElement(&txt, &t); err != nil {
					return "", err
				}
				depth-- // DecodeElement consumed matching EndElement
				if txt == "" {
					continue
				}
				escaped := html.EscapeString(txt)
				// Preserve multiple leading/internal spaces
				escaped = strings.ReplaceAll(escaped, "  ", "&nbsp;&nbsp;")
				var styleParts []string
				if runColor != "" && strings.ToLower(runColor) != "#000000" {
					styleParts = append(styleParts, "color:"+runColor)
				}
				if runUnderline {
					styleParts = append(styleParts, "text-decoration:underline")
				}
				spanOpen, spanClose := "", ""
				if len(styleParts) > 0 {
					spanOpen = `<span style="` + strings.Join(styleParts, ";") + `">`
					spanClose = `</span>`
				}
				if runBold || isHeading {
					escaped = "<strong>" + escaped + "</strong>"
				}
				if runItalic {
					escaped = "<em>" + escaped + "</em>"
				}
				content.WriteString(spanOpen + escaped + spanClose)
			}
		case xml.EndElement:
			depth--
			if t.Name.Local == "r" {
				inRun = false
			}
		}
	}

	inner := content.String()
	if strings.TrimSpace(stripTags(inner)) == "" && !strings.Contains(inner, "<img") {
		return `<p class="sop-spacer">&nbsp;</p>`, nil
	}

	var styles []string
	if align != "" {
		styles = append(styles, "text-align:"+align)
	}
	if leftIndentPx > 0 {
		styles = append(styles, fmt.Sprintf("padding-left:%dpx", leftIndentPx))
	}

	cls := "sop-p"
	plain := strings.TrimSpace(stripTags(inner))
	if isMainSectionHeading(plain) {
		cls = "sop-section-heading"
	}

	if len(styles) > 0 {
		return fmt.Sprintf(`<p class="%s" style="%s">%s</p>`, cls, strings.Join(styles, ";"), inner), nil
	}
	return fmt.Sprintf(`<p class="%s">%s</p>`, cls, inner), nil
}

type tableCell struct {
	html     string
	colSpan  int
	vMerge   string // "restart", "continue", ""
	rowSpan  int
	skip     bool
}

func decodeTable(dec *xml.Decoder, rels map[string]string, files map[string][]byte) (string, error) {
	var rows [][]tableCell
	depth := 1
	var curRow []tableCell
	inRow := false
	inCell := false
	var curCell tableCell
	var cellHTML strings.Builder

	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return "", err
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
					curCell = tableCell{colSpan: 1, rowSpan: 1}
					cellHTML.Reset()
				}
			case "gridSpan":
				if inCell {
					for _, a := range t.Attr {
						if a.Name.Local == "val" {
							if n, err := strconv.Atoi(a.Value); err == nil && n > 1 {
								curCell.colSpan = n
							}
						}
					}
				}
			case "vMerge":
				if inCell {
					val := "continue"
					for _, a := range t.Attr {
						if a.Name.Local == "val" && a.Value == "restart" {
							val = "restart"
						}
					}
					curCell.vMerge = val
				}
			case "p":
				if inCell {
					p, err := decodeParagraph(dec, rels, files)
					if err != nil {
						return "", err
					}
					depth-- // decodeParagraph consumed </w:p>
					cellHTML.WriteString(p)
				}
			}
		case xml.EndElement:
			depth--
			switch t.Name.Local {
			case "tc":
				if inCell {
					curCell.html = cellHTML.String()
					curRow = append(curRow, curCell)
					inCell = false
				}
			case "tr":
				if inRow {
					rows = append(rows, curRow)
					inRow = false
				}
			}
		}
	}

	// Resolve vMerge rowSpans
	for r := 0; r < len(rows); r++ {
		for c := 0; c < len(rows[r]); c++ {
			if rows[r][c].vMerge == "restart" {
				span := 1
				for nr := r + 1; nr < len(rows); nr++ {
					if c < len(rows[nr]) && rows[nr][c].vMerge == "continue" {
						rows[nr][c].skip = true
						span++
					} else {
						break
					}
				}
				rows[r][c].rowSpan = span
			}
		}
	}

	var out strings.Builder
	out.WriteString(`<table class="sop-table">`)
	for rIdx, row := range rows {
		if rIdx == 0 {
			out.WriteString(`<thead><tr class="sop-table-header-row">`)
		} else {
			if rIdx == 1 {
				out.WriteString(`<tbody>`)
			}
			out.WriteString(`<tr>`)
		}
		for _, cell := range row {
			if cell.skip {
				continue
			}
			var attrs strings.Builder
			if cell.colSpan > 1 {
				attrs.WriteString(fmt.Sprintf(` colspan="%d"`, cell.colSpan))
			}
			if cell.rowSpan > 1 {
				attrs.WriteString(fmt.Sprintf(` rowspan="%d"`, cell.rowSpan))
			}
			tag := "td"
			if rIdx == 0 {
				tag = "th"
			}
			out.WriteString(fmt.Sprintf(`<%s%s>%s</%s>`, tag, attrs.String(), cell.html, tag))
		}
		out.WriteString("</tr>")
		if rIdx == 0 {
			out.WriteString(`</thead>`)
		}
	}
	if len(rows) > 1 {
		out.WriteString(`</tbody>`)
	}
	out.WriteString(`</table>`)
	return out.String(), nil
}

func extractHeaderHints(hdrXML []byte, dst *ParsedDocument) {
	dec := xml.NewDecoder(bytes.NewReader(hdrXML))
	var texts []string
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "t" {
			var txt string
			if err := dec.DecodeElement(&txt, &se); err == nil {
				txt = strings.TrimSpace(txt)
				if txt != "" {
					texts = append(texts, txt)
				}
			}
		}
	}

	for i := 0; i < len(texts); i++ {
		up := strings.ToUpper(texts[i])
		if (up == "STANDARD OPERATING PROCEDURE" || up == "WORK INSTRUCTION PROCEDURES") && i+1 < len(texts) {
			cand := texts[i+1]
			if !strings.HasPrefix(strings.ToUpper(cand), "DOCUMENT NO") && !strings.Contains(cand, "[ENTER") {
				dst.TitleHint = cand
			}
		}
		if strings.HasPrefix(up, "DOCUMENT NO") && i+1 < len(texts) {
			cand := texts[i+1]
			if !strings.HasPrefix(strings.ToUpper(cand), "REVISION") && !strings.HasPrefix(strings.ToUpper(cand), "RELATED") && cand != "SOP-" && cand != "WIP-" {
				dst.DocNoHint = cand
			}
		}
		if strings.HasPrefix(up, "RELATED SOP") && i+1 < len(texts) {
			cand := texts[i+1]
			if !strings.HasPrefix(strings.ToUpper(cand), "SUPERSEDES") && cand != "SOP-" {
				dst.RelatedSOPHint = cand
			}
		}
		if strings.HasPrefix(up, "REVISION NO") && i+1 < len(texts) {
			cand := texts[i+1]
			if !strings.HasPrefix(strings.ToUpper(cand), "SUPERSEDES") {
				dst.RevHint = cand
			}
		}
		if strings.HasPrefix(up, "SUPERSEDES") && i+1 < len(texts) {
			cand := texts[i+1]
			if !strings.HasPrefix(strings.ToUpper(cand), "ISSUE DATE") {
				dst.Supersedes = cand
			}
		}
		if strings.HasPrefix(up, "EFFECTIVE DATE") && i+1 < len(texts) {
			cand := texts[i+1]
			if !strings.Contains(cand, "[") {
				dst.EffectiveDate = cand
			}
		}
	}
}

func attrFalse(attrs []xml.Attr) bool {
	for _, a := range attrs {
		if a.Name.Local == "val" && (a.Value == "0" || strings.EqualFold(a.Value, "false")) {
			return true
		}
	}
	return false
}

func attrNone(attrs []xml.Attr) bool {
	for _, a := range attrs {
		if a.Name.Local == "val" && strings.EqualFold(a.Value, "none") {
			return true
		}
	}
	return false
}

func guessImageMime(p string) string {
	switch strings.ToLower(path.Ext(p)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	default:
		return "image/png"
	}
}

func stripTags(s string) string {
	var out strings.Builder
	inTag := false
	for _, r := range s {
		if r == '<' {
			inTag = true
			continue
		}
		if r == '>' {
			inTag = false
			continue
		}
		if !inTag {
			out.WriteRune(r)
		}
	}
	return strings.ReplaceAll(out.String(), "&nbsp;", " ")
}

func isMainSectionHeading(s string) bool {
	// Matches "1. REVISION HISTORY", "2. PURPOSE", "11 END", etc.
	s = strings.TrimSpace(s)
	if len(s) < 4 || len(s) > 85 {
		return false
	}
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 || i > 2 || i >= len(s) {
		return false
	}
	if s[i] == '.' {
		i++
	}
	if i >= len(s) || (s[i] != ' ' && s[i] != '\t') {
		return false
	}
	rest := strings.TrimSpace(s[i:])
	if rest == "" {
		return false
	}
	return rest == strings.ToUpper(rest) && strings.IndexFunc(rest, func(r rune) bool { return r >= 'A' && r <= 'Z' }) >= 0
}
