package docx

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"strings"
)

var (
	ErrInvalidDocx        = errors.New("invalid Microsoft Word (.docx) file uploaded")
	ErrUnofficialTemplate = errors.New("file rejected: You must use the Official NKB SOP Layout (.docx) downloaded from this System. Please click 'Download Official NKB Form (.docx)', fill out your SOP inside it, and upload again")
)

type ValidationResult struct {
	Valid         bool
	HasCustomProp bool
	HasBookmark   bool
	HasNKBHeader  bool
}

// ValidateOfficialTemplate strictly checks that the uploaded .docx bytes originate
// from the Official NKB SOP Form Template downloaded from the System.
func ValidateOfficialTemplate(data []byte) (*ValidationResult, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, ErrInvalidDocx
	}

	res := &ValidationResult{}
	hasDocXML := false

	for _, f := range zr.File {
		name := strings.ToLower(f.Name)
		switch {
		case name == "word/document.xml":
			hasDocXML = true
			raw, err := readZipFile(f, 15<<20)
			if err != nil {
				return nil, ErrInvalidDocx
			}
			if bytes.Contains(raw, []byte(TemplateBookmark)) {
				res.HasBookmark = true
			}
		case name == "docprops/custom.xml":
			raw, err := readZipFile(f, 1<<20)
			if err == nil && bytes.Contains(raw, []byte(TemplateMarkerKey)) && bytes.Contains(raw, []byte(TemplateMarkerValue)) {
				res.HasCustomProp = true
			}
		case strings.HasPrefix(name, "word/header") && strings.HasSuffix(name, ".xml"):
			raw, err := readZipFile(f, 2<<20)
			if err == nil {
				s := strings.ToUpper(string(raw))
				if strings.Contains(s, "STANDARD OPERATING PROCEDURE") && strings.Contains(s, "DOCUMENT NO") {
					res.HasNKBHeader = true
				}
			}
		}
	}

	if !hasDocXML {
		return nil, ErrInvalidDocx
	}

	// Strict check:
	// Must have the embedded System Custom Property (preserved by MS Word, WPS, LibreOffice)
	// OR both the embedded official bookmark AND the official NKB header table.
	if res.HasCustomProp || (res.HasBookmark && res.HasNKBHeader) {
		res.Valid = true
		return res, nil
	}

	return res, ErrUnofficialTemplate
}

func readZipFile(f *zip.File, maxBytes int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, maxBytes))
}
