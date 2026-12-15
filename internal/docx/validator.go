package docx

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"strings"
)

var (
	ErrInvalidDocx           = errors.New("invalid Microsoft Word (.docx) file uploaded")
	ErrUnofficialTemplate    = errors.New("file rejected: You must use the Official NKB SOP Format (.docx) downloaded from this System. Please click 'Download Official NKB SOP Format (.docx)', fill out your SOP inside it, and upload again")
	ErrUnofficialWIPTemplate = errors.New("file rejected: You must use the Official NKB WIP (Work Instruction Procedures) Format (.docx) downloaded from this System. Please click 'Download Official NKB WIP Format (.docx)', fill out your WIP inside it, and upload again")
)

type ValidationResult struct {
	Valid         bool
	DocType       string // "SOP" or "WIP"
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

	res := &ValidationResult{DocType: "SOP"}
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

	if res.HasCustomProp || (res.HasBookmark && res.HasNKBHeader) {
		res.Valid = true
		return res, nil
	}

	return res, ErrUnofficialTemplate
}

// ValidateOfficialWIPTemplate strictly checks that the uploaded .docx bytes originate
// from the Official NKB Work Instruction Procedures (WIP) Form Template downloaded from the System.
func ValidateOfficialWIPTemplate(data []byte) (*ValidationResult, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, ErrInvalidDocx
	}

	res := &ValidationResult{DocType: "WIP"}
	hasDocXML := false

	for _, f := range zr.File {
		name := strings.ToLower(f.Name)
		switch {
		case name == "word/document.xml":
			hasDocXML = true
			raw, err := readZipFile(f, 25<<20)
			if err != nil {
				return nil, ErrInvalidDocx
			}
			if bytes.Contains(raw, []byte(WIPTemplateBookmark)) {
				res.HasBookmark = true
			}
		case name == "docprops/custom.xml":
			raw, err := readZipFile(f, 1<<20)
			if err == nil && bytes.Contains(raw, []byte(WIPTemplateMarkerKey)) && bytes.Contains(raw, []byte(WIPTemplateMarkerValue)) {
				res.HasCustomProp = true
			}
		case strings.HasPrefix(name, "word/header") && strings.HasSuffix(name, ".xml"):
			raw, err := readZipFile(f, 2<<20)
			if err == nil {
				s := strings.ToUpper(string(raw))
				if strings.Contains(s, "WORK INSTRUCTION PROCEDURES") && strings.Contains(s, "DOCUMENT NO") {
					res.HasNKBHeader = true
				}
			}
		}
	}

	if !hasDocXML {
		return nil, ErrInvalidDocx
	}

	if res.HasCustomProp || (res.HasBookmark && res.HasNKBHeader) {
		res.Valid = true
		return res, nil
	}

	return res, ErrUnofficialWIPTemplate
}

func readZipFile(f *zip.File, maxBytes int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, maxBytes))
}
