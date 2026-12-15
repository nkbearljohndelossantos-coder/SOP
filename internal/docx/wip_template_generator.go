package docx

import (
	"archive/zip"
	"bytes"
	"fmt"
	"strings"
)

const (
	WIPTemplateMarkerKey   = "NKB_WIP_SYSTEM_TEMPLATE"
	WIPTemplateMarkerValue = "NKB-WIP-FORM-V1"
	WIPTemplateBookmark    = "NKB_OFFICIAL_WIP_FORM_V1"
)

type WIPTemplateDefaults struct {
	Title      string
	DocNo      string
	RelatedSOP string
	RevisionNo string
	Supersedes string
}

// GenerateOfficialWIPTemplate creates the official downloadable NKB Landscape
// Work Instruction Procedures (WIP) Word (.docx) form with embedded NKB logo,
// repeating WIP header, 4-column Process/Operation Step/Acceptance Criteria/Pictures
// table, and the strict System recognition marker.
func GenerateOfficialWIPTemplate(logoPNG []byte, defs WIPTemplateDefaults) ([]byte, error) {
	if strings.TrimSpace(defs.Title) == "" {
		defs.Title = "[ENTER WIP TITLE HERE]"
	}
	if strings.TrimSpace(defs.DocNo) == "" {
		defs.DocNo = "WIP-"
	}
	if strings.TrimSpace(defs.RelatedSOP) == "" {
		defs.RelatedSOP = "SOP-"
	}
	if strings.TrimSpace(defs.RevisionNo) == "" {
		defs.RevisionNo = "00"
	}
	if strings.TrimSpace(defs.Supersedes) == "" {
		defs.Supersedes = "nil"
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	files := map[string][]byte{
		"[Content_Types].xml":          []byte(contentTypesXML),
		"_rels/.rels":                  []byte(rootRelsXML),
		"docProps/core.xml":            []byte(wipCorePropsXML),
		"docProps/app.xml":             []byte(appPropsXML),
		"docProps/custom.xml":          []byte(wipCustomPropsXML),
		"word/_rels/document.xml.rels": []byte(docRelsXML),
		"word/_rels/header1.xml.rels":  []byte(headerRelsXML),
		"word/styles.xml":              []byte(stylesXML),
		"word/header1.xml":             []byte(buildWIPHeaderXML(defs)),
		"word/footer1.xml":             []byte(footerXML),
		"word/document.xml":            []byte(buildWIPDocumentXML()),
		"word/media/nkb_logo.png":      logoPNG,
	}

	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			return nil, fmt.Errorf("create wip zip entry %s: %w", name, err)
		}
		if _, err := w.Write(content); err != nil {
			return nil, fmt.Errorf("write wip zip entry %s: %w", name, err)
		}
	}

	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("close wip docx zip: %w", err)
	}
	return buf.Bytes(), nil
}

const wipCorePropsXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties"
  xmlns:dc="http://purl.org/dc/elements/1.1/"
  xmlns:dcterms="http://purl.org/dc/terms/"
  xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
  <dc:title>NKB Work Instruction Procedures</dc:title>
  <dc:creator>NKB SOP Management System</dc:creator>
  <dc:subject>Official NKB WIP Form Template (NKB-WIP-FORM-V1)</dc:subject>
</cp:coreProperties>`

const wipCustomPropsXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/custom-properties"
  xmlns:vt="http://schemas.openxmlformats.org/officeDocument/2006/docPropsVTypes">
  <property fmtid="{D5CDD505-2E9C-101B-9397-08002B2CF9AE}" pid="2" name="NKB_WIP_SYSTEM_TEMPLATE">
    <vt:lpwstr>NKB-WIP-FORM-V1</vt:lpwstr>
  </property>
  <property fmtid="{D5CDD505-2E9C-101B-9397-08002B2CF9AE}" pid="3" name="NKB_SOP_ISSUER">
    <vt:lpwstr>NKB MANUFACTURING CORPORATION</vt:lpwstr>
  </property>
</Properties>`

func buildWIPHeaderXML(defs WIPTemplateDefaults) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:hdr xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"
       xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"
       xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"
       xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"
       xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture">
  <w:tbl>
    <w:tblPr>
      <w:tblW w:w="14400" w:type="dxa"/>
      <w:tblBorders>
        <w:top w:val="single" w:sz="6" w:space="0" w:color="333333"/>
        <w:left w:val="single" w:sz="6" w:space="0" w:color="333333"/>
        <w:bottom w:val="single" w:sz="6" w:space="0" w:color="333333"/>
        <w:right w:val="single" w:sz="6" w:space="0" w:color="333333"/>
        <w:insideH w:val="single" w:sz="6" w:space="0" w:color="333333"/>
        <w:insideV w:val="single" w:sz="6" w:space="0" w:color="333333"/>
      </w:tblBorders>
      <w:tblCellMar>
        <w:top w:w="50" w:type="dxa"/>
        <w:left w:w="90" w:type="dxa"/>
        <w:bottom w:w="50" w:type="dxa"/>
        <w:right w:w="90" w:type="dxa"/>
      </w:tblCellMar>
    </w:tblPr>
    <w:tblGrid>
      <w:gridCol w:w="3700"/>
      <w:gridCol w:w="2400"/>
      <w:gridCol w:w="4800"/>
      <w:gridCol w:w="3500"/>
    </w:tblGrid>
    <!-- Row 1: Logo (vMerge restart) + WORK INSTRUCTION PROCEDURES (gridSpan 3) -->
    <w:tr>
      <w:tc>
        <w:tcPr>
          <w:tcW w:w="3700" w:type="dxa"/>
          <w:vMerge w:val="restart"/>
          <w:vAlign w:val="center"/>
        </w:tcPr>
        <w:p>
          <w:pPr><w:jc w:val="center"/><w:spacing w:after="0"/></w:pPr>
          <w:r>
            <w:drawing>
              <wp:inline distT="0" distB="0" distL="0" distR="0">
                <wp:extent cx="1380000" cy="1164000"/>
                <wp:docPr id="1" name="NKB Logo"/>
                <a:graphic>
                  <a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture">
                    <pic:pic>
                      <pic:nvPicPr>
                        <pic:cNvPr id="1" name="nkb_logo.png"/>
                        <pic:cNvPicPr/>
                      </pic:nvPicPr>
                      <pic:blipFill>
                        <a:blip r:embed="rIdLogo"/>
                        <a:stretch><a:fillRect/></a:stretch>
                      </pic:blipFill>
                      <pic:spPr>
                        <a:xfrm><a:off x="0" y="0"/><a:ext cx="1380000" cy="1164000"/></a:xfrm>
                        <a:prstGeom prst="rect"><a:avLst/></a:prstGeom>
                      </pic:spPr>
                    </pic:pic>
                  </a:graphicData>
                </a:graphic>
              </wp:inline>
            </w:drawing>
          </w:r>
        </w:p>
      </w:tc>
      <w:tc>
        <w:tcPr>
          <w:tcW w:w="10700" w:type="dxa"/>
          <w:gridSpan w:val="3"/>
          <w:vAlign w:val="center"/>
        </w:tcPr>
        <w:p>
          <w:pPr><w:jc w:val="center"/><w:spacing w:after="0"/></w:pPr>
          <w:r><w:rPr><w:b/><w:sz w:val="22"/></w:rPr><w:t>WORK INSTRUCTION PROCEDURES</w:t></w:r>
        </w:p>
      </w:tc>
    </w:tr>
    <!-- Row 2: Logo cont + Title (vMerge restart) + Document No. + Revision No. (vMerge restart) -->
    <w:tr>
      <w:tc><w:tcPr><w:tcW w:w="3700" w:type="dxa"/><w:vMerge/></w:tcPr><w:p><w:pPr><w:spacing w:after="0"/></w:pPr></w:p></w:tc>
      <w:tc>
        <w:tcPr>
          <w:tcW w:w="2400" w:type="dxa"/>
          <w:vMerge w:val="restart"/>
          <w:vAlign w:val="center"/>
        </w:tcPr>
        <w:p>
          <w:pPr><w:jc w:val="center"/><w:spacing w:after="0"/></w:pPr>
          <w:r><w:rPr><w:b/><w:sz w:val="20"/></w:rPr><w:t>%s</w:t></w:r>
        </w:p>
      </w:tc>
      <w:tc>
        <w:tcPr><w:tcW w:w="4800" w:type="dxa"/></w:tcPr>
        <w:p><w:pPr><w:spacing w:after="0"/></w:pPr><w:r><w:rPr><w:b/><w:sz w:val="18"/></w:rPr><w:t xml:space="preserve">Document No.: </w:t></w:r><w:r><w:rPr><w:sz w:val="18"/></w:rPr><w:t>%s</w:t></w:r></w:p>
      </w:tc>
      <w:tc>
        <w:tcPr><w:tcW w:w="3500" w:type="dxa"/><w:vMerge w:val="restart"/><w:vAlign w:val="center"/></w:tcPr>
        <w:p><w:pPr><w:spacing w:after="0"/></w:pPr><w:r><w:rPr><w:b/><w:sz w:val="18"/></w:rPr><w:t>Revision No.:</w:t></w:r></w:p>
        <w:p><w:pPr><w:jc w:val="center"/><w:spacing w:after="0"/></w:pPr><w:r><w:rPr><w:sz w:val="18"/></w:rPr><w:t>%s</w:t></w:r></w:p>
      </w:tc>
    </w:tr>
    <!-- Row 3: Logo cont + Title cont + Related SOP + Revision cont -->
    <w:tr>
      <w:tc><w:tcPr><w:tcW w:w="3700" w:type="dxa"/><w:vMerge/></w:tcPr><w:p><w:pPr><w:spacing w:after="0"/></w:pPr></w:p></w:tc>
      <w:tc><w:tcPr><w:tcW w:w="2400" w:type="dxa"/><w:vMerge/></w:tcPr><w:p><w:pPr><w:spacing w:after="0"/></w:pPr></w:p></w:tc>
      <w:tc>
        <w:tcPr><w:tcW w:w="4800" w:type="dxa"/></w:tcPr>
        <w:p><w:pPr><w:spacing w:after="0"/></w:pPr><w:r><w:rPr><w:b/><w:sz w:val="18"/></w:rPr><w:t xml:space="preserve">Related SOP: </w:t></w:r><w:r><w:rPr><w:sz w:val="18"/></w:rPr><w:t>%s</w:t></w:r></w:p>
      </w:tc>
      <w:tc><w:tcPr><w:tcW w:w="3500" w:type="dxa"/><w:vMerge/></w:tcPr><w:p><w:pPr><w:spacing w:after="0"/></w:pPr></w:p></w:tc>
    </w:tr>
    <!-- Row 4: Logo cont + Title cont + Supersedes + Issue Date -->
    <w:tr>
      <w:tc><w:tcPr><w:tcW w:w="3700" w:type="dxa"/><w:vMerge/></w:tcPr><w:p><w:pPr><w:spacing w:after="0"/></w:pPr></w:p></w:tc>
      <w:tc><w:tcPr><w:tcW w:w="2400" w:type="dxa"/><w:vMerge/></w:tcPr><w:p><w:pPr><w:spacing w:after="0"/></w:pPr></w:p></w:tc>
      <w:tc>
        <w:tcPr><w:tcW w:w="4800" w:type="dxa"/></w:tcPr>
        <w:p><w:pPr><w:spacing w:after="0"/></w:pPr><w:r><w:rPr><w:b/><w:sz w:val="18"/></w:rPr><w:t xml:space="preserve">Supersedes: </w:t></w:r><w:r><w:rPr><w:sz w:val="18"/></w:rPr><w:t>%s</w:t></w:r></w:p>
      </w:tc>
      <w:tc>
        <w:tcPr><w:tcW w:w="3500" w:type="dxa"/></w:tcPr>
        <w:p><w:pPr><w:spacing w:after="0"/></w:pPr><w:r><w:rPr><w:b/><w:sz w:val="18"/></w:rPr><w:t>Issue Date:</w:t></w:r></w:p>
      </w:tc>
    </w:tr>
    <!-- Row 5: Logo cont + Title cont + Page X of Y + Effective Date -->
    <w:tr>
      <w:tc><w:tcPr><w:tcW w:w="3700" w:type="dxa"/><w:vMerge/></w:tcPr><w:p><w:pPr><w:spacing w:after="0"/></w:pPr></w:p></w:tc>
      <w:tc><w:tcPr><w:tcW w:w="2400" w:type="dxa"/><w:vMerge/></w:tcPr><w:p><w:pPr><w:spacing w:after="0"/></w:pPr></w:p></w:tc>
      <w:tc>
        <w:tcPr><w:tcW w:w="4800" w:type="dxa"/></w:tcPr>
        <w:p>
          <w:pPr><w:spacing w:after="0"/></w:pPr>
          <w:r><w:rPr><w:b/><w:sz w:val="18"/></w:rPr><w:t xml:space="preserve">Page: </w:t></w:r>
          <w:r><w:rPr><w:sz w:val="18"/></w:rPr><w:fldChar w:fldCharType="begin"/></w:r>
          <w:r><w:rPr><w:sz w:val="18"/></w:rPr><w:instrText xml:space="preserve"> PAGE </w:instrText></w:r>
          <w:r><w:rPr><w:sz w:val="18"/></w:rPr><w:fldChar w:fldCharType="end"/></w:r>
          <w:r><w:rPr><w:sz w:val="18"/></w:rPr><w:t xml:space="preserve"> of </w:t></w:r>
          <w:r><w:rPr><w:sz w:val="18"/></w:rPr><w:fldChar w:fldCharType="begin"/></w:r>
          <w:r><w:rPr><w:sz w:val="18"/></w:rPr><w:instrText xml:space="preserve"> NUMPAGES </w:instrText></w:r>
          <w:r><w:rPr><w:sz w:val="18"/></w:rPr><w:fldChar w:fldCharType="end"/></w:r>
        </w:p>
      </w:tc>
      <w:tc>
        <w:tcPr><w:tcW w:w="3500" w:type="dxa"/></w:tcPr>
        <w:p><w:pPr><w:spacing w:after="0"/></w:pPr><w:r><w:rPr><w:b/><w:sz w:val="18"/></w:rPr><w:t>Effective Date:</w:t></w:r></w:p>
      </w:tc>
    </w:tr>
  </w:tbl>
  <w:p><w:pPr><w:spacing w:after="60"/></w:pPr></w:p>
</w:hdr>`, xmlEsc(defs.Title), xmlEsc(defs.DocNo), xmlEsc(defs.RevisionNo), xmlEsc(defs.RelatedSOP), xmlEsc(defs.Supersedes))
}

func buildWIPDocumentXML() string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"
            xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <w:body>
    <w:bookmarkStart w:id="998" w:name="NKB_OFFICIAL_WIP_FORM_V1"/>
    <w:bookmarkEnd w:id="998"/>

    <w:tbl>
      <w:tblPr>
        <w:tblW w:w="14400" w:type="dxa"/>
        <w:tblBorders>
          <w:top w:val="single" w:sz="6" w:space="0" w:color="333333"/>
          <w:left w:val="single" w:sz="6" w:space="0" w:color="333333"/>
          <w:bottom w:val="single" w:sz="6" w:space="0" w:color="333333"/>
          <w:right w:val="single" w:sz="6" w:space="0" w:color="333333"/>
          <w:insideH w:val="single" w:sz="6" w:space="0" w:color="333333"/>
          <w:insideV w:val="single" w:sz="6" w:space="0" w:color="333333"/>
        </w:tblBorders>
        <w:tblCellMar>
          <w:top w:w="90" w:type="dxa"/><w:left w:w="110" w:type="dxa"/>
          <w:bottom w:w="90" w:type="dxa"/><w:right w:w="110" w:type="dxa"/>
        </w:tblCellMar>
      </w:tblPr>
      <w:tblGrid>
        <w:gridCol w:w="1200"/>
        <w:gridCol w:w="3800"/>
        <w:gridCol w:w="3400"/>
        <w:gridCol w:w="6000"/>
      </w:tblGrid>
      <!-- Gray Header Row -->
      <w:tr>
        <w:trPr><w:tblHeader/></w:trPr>
        <w:tc><w:tcPr><w:tcW w:w="1200" w:type="dxa"/><w:shd w:val="clear" w:color="auto" w:fill="BFBFBF"/><w:vAlign w:val="center"/></w:tcPr><w:p><w:pPr><w:jc w:val="center"/><w:spacing w:after="0"/></w:pPr><w:r><w:rPr><w:b/><w:sz w:val="20"/></w:rPr><w:t>PROCESS</w:t></w:r></w:p></w:tc>
        <w:tc><w:tcPr><w:tcW w:w="3800" w:type="dxa"/><w:shd w:val="clear" w:color="auto" w:fill="BFBFBF"/><w:vAlign w:val="center"/></w:tcPr><w:p><w:pPr><w:jc w:val="center"/><w:spacing w:after="0"/></w:pPr><w:r><w:rPr><w:b/><w:sz w:val="20"/></w:rPr><w:t>OPERATION STEP</w:t></w:r></w:p></w:tc>
        <w:tc><w:tcPr><w:tcW w:w="3400" w:type="dxa"/><w:shd w:val="clear" w:color="auto" w:fill="BFBFBF"/><w:vAlign w:val="center"/></w:tcPr><w:p><w:pPr><w:jc w:val="center"/><w:spacing w:after="0"/></w:pPr><w:r><w:rPr><w:b/><w:sz w:val="20"/></w:rPr><w:t>ACCEPTANCE CRITERIA</w:t></w:r></w:p></w:tc>
        <w:tc><w:tcPr><w:tcW w:w="6000" w:type="dxa"/><w:shd w:val="clear" w:color="auto" w:fill="BFBFBF"/><w:vAlign w:val="center"/></w:tcPr><w:p><w:pPr><w:jc w:val="center"/><w:spacing w:after="0"/></w:pPr><w:r><w:rPr><w:b/><w:sz w:val="20"/></w:rPr><w:t>PICTURES</w:t></w:r></w:p></w:tc>
      </w:tr>
      <!-- Sample Step 1 -->
      <w:tr>
        <w:tc><w:tcPr><w:tcW w:w="1200" w:type="dxa"/><w:vAlign w:val="center"/></w:tcPr><w:p><w:pPr><w:jc w:val="center"/><w:spacing w:after="0"/></w:pPr><w:r><w:t>1</w:t></w:r></w:p></w:tc>
        <w:tc><w:tcPr><w:tcW w:w="3800" w:type="dxa"/><w:vAlign w:val="center"/></w:tcPr><w:p><w:pPr><w:jc w:val="center"/><w:spacing w:after="0"/></w:pPr><w:r><w:t>Describe the first operational step clearly here.</w:t></w:r></w:p></w:tc>
        <w:tc><w:tcPr><w:tcW w:w="3400" w:type="dxa"/><w:vAlign w:val="center"/></w:tcPr><w:p><w:pPr><w:jc w:val="center"/><w:spacing w:after="0"/></w:pPr><w:r><w:t>State the required quality / safety acceptance criteria for Step 1.</w:t></w:r></w:p></w:tc>
        <w:tc><w:tcPr><w:tcW w:w="6000" w:type="dxa"/><w:vAlign w:val="center"/></w:tcPr><w:p><w:pPr><w:jc w:val="center"/><w:spacing w:after="0"/></w:pPr><w:r><w:rPr><w:i/><w:color w:val="666666"/></w:rPr><w:t>[Insert Step 1 Reference Picture(s) Here]</w:t></w:r></w:p></w:tc>
      </w:tr>
      <!-- Sample Step 2 -->
      <w:tr>
        <w:tc><w:tcPr><w:tcW w:w="1200" w:type="dxa"/><w:vAlign w:val="center"/></w:tcPr><w:p><w:pPr><w:jc w:val="center"/><w:spacing w:after="0"/></w:pPr><w:r><w:t>2</w:t></w:r></w:p></w:tc>
        <w:tc><w:tcPr><w:tcW w:w="3800" w:type="dxa"/><w:vAlign w:val="center"/></w:tcPr><w:p><w:pPr><w:jc w:val="center"/><w:spacing w:after="0"/></w:pPr><w:r><w:t>Describe the next operational step clearly here.</w:t></w:r></w:p></w:tc>
        <w:tc><w:tcPr><w:tcW w:w="3400" w:type="dxa"/><w:vAlign w:val="center"/></w:tcPr><w:p><w:pPr><w:jc w:val="center"/><w:spacing w:after="0"/></w:pPr><w:r><w:t>State the required acceptance criteria for Step 2.</w:t></w:r></w:p></w:tc>
        <w:tc><w:tcPr><w:tcW w:w="6000" w:type="dxa"/><w:vAlign w:val="center"/></w:tcPr><w:p><w:pPr><w:jc w:val="center"/><w:spacing w:after="0"/></w:pPr><w:r><w:rPr><w:i/><w:color w:val="666666"/></w:rPr><w:t>[Insert Step 2 Reference Picture(s) Here]</w:t></w:r></w:p></w:tc>
      </w:tr>
      <!-- Sample Step 3 -->
      <w:tr>
        <w:tc><w:tcPr><w:tcW w:w="1200" w:type="dxa"/><w:vAlign w:val="center"/></w:tcPr><w:p><w:pPr><w:jc w:val="center"/><w:spacing w:after="0"/></w:pPr><w:r><w:t>3</w:t></w:r></w:p></w:tc>
        <w:tc><w:tcPr><w:tcW w:w="3800" w:type="dxa"/><w:vAlign w:val="center"/></w:tcPr><w:p><w:pPr><w:jc w:val="center"/><w:spacing w:after="0"/></w:pPr><w:r><w:t>Add more rows as needed for additional steps.</w:t></w:r></w:p></w:tc>
        <w:tc><w:tcPr><w:tcW w:w="3400" w:type="dxa"/><w:vAlign w:val="center"/></w:tcPr><w:p><w:pPr><w:jc w:val="center"/><w:spacing w:after="0"/></w:pPr><w:r><w:t>State the acceptance criteria or checklist items.</w:t></w:r></w:p></w:tc>
        <w:tc><w:tcPr><w:tcW w:w="6000" w:type="dxa"/><w:vAlign w:val="center"/></w:tcPr><w:p><w:pPr><w:jc w:val="center"/><w:spacing w:after="0"/></w:pPr><w:r><w:rPr><w:i/><w:color w:val="666666"/></w:rPr><w:t>[Insert Step 3 Reference Picture(s) Here]</w:t></w:r></w:p></w:tc>
      </w:tr>
      <!-- End Row -->
      <w:tr>
        <w:tc><w:tcPr><w:tcW w:w="1200" w:type="dxa"/><w:vAlign w:val="center"/></w:tcPr><w:p><w:pPr><w:jc w:val="center"/><w:spacing w:after="0"/></w:pPr><w:r><w:t>4</w:t></w:r></w:p></w:tc>
        <w:tc><w:tcPr><w:tcW w:w="13200" w:type="dxa"/><w:gridSpan w:val="3"/><w:vAlign w:val="center"/></w:tcPr><w:p><w:pPr><w:jc w:val="center"/><w:spacing w:after="0"/></w:pPr><w:r><w:rPr><w:b/></w:rPr><w:t>End</w:t></w:r></w:p></w:tc>
      </w:tr>
    </w:tbl>

    <w:sectPr>
      <w:headerReference w:type="default" r:id="rId2"/>
      <w:footerReference w:type="default" r:id="rId3"/>
      <w:pgSz w:w="15840" w:h="12240" w:orient="landscape"/>
      <w:pgMar w:top="1850" w:right="720" w:bottom="850" w:left="720" w:header="450" w:footer="400" w:gutter="0"/>
    </w:sectPr>
  </w:body>
</w:document>`
}
