package pdfengine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"

	"nkb-sop-system/internal/models"
)

type Signatory struct {
	RoleLabel     string // e.g., "PREPARED BY", "APPROVED BY"
	FullName      string
	Position      string
	Department    string
	SignaturePath string // filename inside signDir
	Status        string // "SIGNED", "PENDING", "RETURNED"
	SignedAt      string // formatted date/time
	Remarks       string
}

type RenderInput struct {
	DocType       string // "SOP" (Portrait) or "WIP" (Landscape)
	DocNo         string
	RelatedSOP    string
	Title         string
	RevisionNo    string
	Supersedes    string
	IssueDate     string
	EffectiveDate string
	Status        string
	SignLayout    string // "classic-grid", "executive-navy-gold", "iso-table-rows", "minimal-clean"
	BodyHTML      string
	Signatories   []Signatory
}

type Renderer struct {
	browserPath string
	signDir     string
	logoDataURI string
	mu          sync.Mutex
}

func NewRenderer(browserPath, signDir string, logoPNG []byte) *Renderer {
	logoB64 := base64.StdEncoding.EncodeToString(logoPNG)
	return &Renderer{
		browserPath: browserPath,
		signDir:     signDir,
		logoDataURI: "data:image/png;base64," + logoB64,
	}
}

// RenderPDF builds the official NKB Manufacturing Corporation SOP PDF with repeating
// NKB header (including live Page X of Y), repeating Confidential footer, Word body content,
// and stamped Signatory & Approval Block. Returns PDF bytes and SHA-256 hex hash.
func (r *Renderer) RenderPDF(in RenderInput) ([]byte, string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.browserPath == "" {
		return nil, "", fmt.Errorf("no headless browser (Microsoft Edge / Chrome) found for PDF rendering")
	}

	bodyDoc := r.buildBodyHTML(in)
	headerTmpl := r.buildHeaderTemplate(in)
	footerTmpl := r.buildFooterTemplate(in)

	// Write body HTML to a temporary file so headless browser renders cleanly without data URI size limits.
	tmpDir, err := os.MkdirTemp("", "nkb-sop-pdf-*")
	if err != nil {
		return nil, "", fmt.Errorf("create temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	htmlPath := filepath.Join(tmpDir, "sop.html")
	if err := os.WriteFile(htmlPath, []byte(bodyDoc), 0o600); err != nil {
		return nil, "", fmt.Errorf("write temp html: %w", err)
	}

	fileURL := "file:///" + filepath.ToSlash(htmlPath)

	allocOpts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(r.browserPath),
		chromedp.Flag("headless", "new"),
		chromedp.Flag("disable-gpu", true),
		chromedp.Flag("no-sandbox", true),
		chromedp.Flag("disable-dev-shm-usage", true),
	)

	allocCtx, allocCancel := chromedp.NewExecAllocator(context.Background(), allocOpts...)
	defer allocCancel()

	ctx, cancel := chromedp.NewContext(allocCtx)
	defer cancel()

	if err := chromedp.Do(ctx,
		chromedp.Navigate(fileURL),
		chromedp.WaitReady(chromedp.CSS("body")),
	); err != nil {
		return nil, "", fmt.Errorf("navigate temp html via headless browser: %w", err)
	}

	printCtx, timeoutCancel := context.WithTimeout(ctx, 45*time.Second)
	defer timeoutCancel()

	isWIP := strings.EqualFold(strings.TrimSpace(in.DocType), "WIP")
	tTrue := true
	tFalse := false
	paperW := 8.5
	paperH := 11.0
	mTop := 1.52
	mBottom := 0.68
	mLeft := 0.65
	mRight := 0.65
	if isWIP {
		// Landscape US Letter matching official NKB Work Instruction Procedures layout
		paperW = 11.0
		paperH = 8.5
		mTop = 1.48
		mBottom = 0.62
		mLeft = 0.45
		mRight = 0.45
	}

	pdfRes, err := chromedp.Call(printCtx, page.PrintToPDF, page.PrintToPDFParams{
		PrintBackground:     &tTrue,
		DisplayHeaderFooter: &tTrue,
		HeaderTemplate:      headerTmpl,
		FooterTemplate:      footerTmpl,
		PaperWidth:          paperW,
		PaperHeight:         paperH,
		MarginTop:           &mTop,
		MarginBottom:        &mBottom,
		MarginLeft:          &mLeft,
		MarginRight:         &mRight,
		PreferCSSPageSize:   &tFalse,
	})
	if err != nil {
		return nil, "", fmt.Errorf("render pdf via headless browser: %w", err)
	}
	pdfBuf := pdfRes.Data

	sum := sha256.Sum256(pdfBuf)
	return pdfBuf, hex.EncodeToString(sum[:]), nil
}

func (r *Renderer) buildHeaderTemplate(in RenderInput) string {
	if strings.EqualFold(strings.TrimSpace(in.DocType), "WIP") {
		return r.buildWIPHeaderTemplate(in)
	}
	title := strings.ToUpper(strings.TrimSpace(in.Title))
	if title == "" {
		title = "STANDARD OPERATING PROCEDURE"
	}
	docNo := strings.TrimSpace(in.DocNo)
	if docNo == "" {
		docNo = "SOP-"
	}
	revNo := strings.TrimSpace(in.RevisionNo)
	if revNo == "" {
		revNo = "00"
	}
	supersedes := strings.TrimSpace(in.Supersedes)
	if supersedes == "" {
		supersedes = "nil"
	}
	issueDate := strings.TrimSpace(in.IssueDate)
	effDate := strings.TrimSpace(in.EffectiveDate)

	return fmt.Sprintf(`
<div style="width:100%%; padding: 0 0.65in; box-sizing: border-box; font-family: Calibri, 'Segoe UI', Arial, sans-serif; -webkit-print-color-adjust: exact;">
  <table style="width:100%%; border-collapse: collapse; table-layout: fixed; border: 1px solid #222222; color: #111111;">
    <colgroup>
      <col style="width: 27%%;"/>
      <col style="width: 25%%;"/>
      <col style="width: 24%%;"/>
      <col style="width: 24%%;"/>
    </colgroup>
    <tr>
      <td rowspan="4" style="border: 1px solid #222222; text-align: center; vertical-align: middle; padding: 4px 6px;">
        <img src="%s" style="max-width: 100%%; max-height: 76px; object-fit: contain; display: block; margin: 0 auto;"/>
      </td>
      <td colspan="3" style="border: 1px solid #222222; text-align: center; vertical-align: middle; font-size: 10.5pt; font-weight: 700; padding: 3px 6px; letter-spacing: 0.3px;">
        STANDARD OPERATING PROCEDURE
      </td>
    </tr>
    <tr>
      <td rowspan="3" style="border: 1px solid #222222; text-align: center; vertical-align: middle; font-size: 9.5pt; font-weight: 700; padding: 5px 6px; line-height: 1.25;">
        %s
      </td>
      <td style="border: 1px solid #222222; padding: 2px 6px; font-size: 8.5pt; line-height: 1.2;">
        <div style="font-weight: 700;">Document No.:</div>
        <div style="text-align: center; font-weight: 500;">%s</div>
      </td>
      <td style="border: 1px solid #222222; padding: 2px 6px; font-size: 8.5pt; line-height: 1.2;">
        <div style="font-weight: 700;">Revision No.:</div>
        <div style="text-align: center; font-weight: 500;">%s</div>
      </td>
    </tr>
    <tr>
      <td style="border: 1px solid #222222; padding: 2px 6px; font-size: 8.5pt; line-height: 1.2;">
        <div style="font-weight: 700;">Supersedes:</div>
        <div style="text-align: center; font-weight: 500;">%s</div>
      </td>
      <td style="border: 1px solid #222222; padding: 2px 6px; font-size: 8.5pt; line-height: 1.2;">
        <div style="font-weight: 700;">Issue Date:</div>
        <div style="text-align: center; font-weight: 500;">%s</div>
      </td>
    </tr>
    <tr>
      <td style="border: 1px solid #222222; padding: 2px 6px; font-size: 8.5pt; line-height: 1.2; text-align: center;">
        <div>Page</div>
        <div style="font-weight: 700;"><span class="pageNumber"></span> of <span class="totalPages"></span></div>
      </td>
      <td style="border: 1px solid #222222; padding: 2px 6px; font-size: 8.5pt; line-height: 1.2;">
        <div style="font-weight: 700;">Effective Date:</div>
        <div style="text-align: center; font-weight: 500;">%s</div>
      </td>
    </tr>
  </table>
</div>`,
		r.logoDataURI,
		html.EscapeString(title),
		html.EscapeString(docNo),
		html.EscapeString(revNo),
		html.EscapeString(supersedes),
		html.EscapeString(issueDate),
		html.EscapeString(effDate),
	)
}

func (r *Renderer) buildWIPHeaderTemplate(in RenderInput) string {
	title := strings.ToUpper(strings.TrimSpace(in.Title))
	if title == "" {
		title = "WORK INSTRUCTION PROCEDURES"
	}
	docNo := strings.TrimSpace(in.DocNo)
	if docNo == "" {
		docNo = "WIP-"
	}
	relatedSOP := strings.TrimSpace(in.RelatedSOP)
	if relatedSOP == "" {
		relatedSOP = "N/A"
	}
	revNo := strings.TrimSpace(in.RevisionNo)
	if revNo == "" {
		revNo = "00"
	}
	supersedes := strings.TrimSpace(in.Supersedes)
	if supersedes == "" {
		supersedes = "nil"
	}
	issueDate := strings.TrimSpace(in.IssueDate)
	effDate := strings.TrimSpace(in.EffectiveDate)

	return fmt.Sprintf(`
<div style="width:100%%; padding: 0 0.45in; box-sizing: border-box; font-family: Calibri, 'Segoe UI', Arial, sans-serif; -webkit-print-color-adjust: exact;">
  <table style="width:100%%; border-collapse: collapse; table-layout: fixed; border: 1px solid #222222; color: #111111;">
    <colgroup>
      <col style="width: 26%%;"/>
      <col style="width: 17%%;"/>
      <col style="width: 33%%;"/>
      <col style="width: 24%%;"/>
    </colgroup>
    <tr>
      <td rowspan="5" style="border: 1px solid #222222; text-align: center; vertical-align: middle; padding: 4px 8px;">
        <img src="%s" style="max-width: 100%%; max-height: 78px; object-fit: contain; display: block; margin: 0 auto;"/>
      </td>
      <td colspan="3" style="border: 1px solid #222222; text-align: center; vertical-align: middle; font-size: 10.5pt; font-weight: 700; padding: 3px 6px; letter-spacing: 0.3px;">
        WORK INSTRUCTION PROCEDURES
      </td>
    </tr>
    <tr>
      <td rowspan="4" style="border: 1px solid #222222; text-align: center; vertical-align: middle; font-size: 9.8pt; font-weight: 700; padding: 5px 6px; line-height: 1.25;">
        %s
      </td>
      <td style="border: 1px solid #222222; padding: 2px 7px; font-size: 8.5pt; line-height: 1.25;">
        <strong>Document No.:</strong> %s
      </td>
      <td rowspan="2" style="border: 1px solid #222222; padding: 2px 7px; font-size: 8.5pt; line-height: 1.25; vertical-align: top;">
        <div style="font-weight: 700;">Revision No.:</div>
        <div style="text-align: center; font-weight: 500; margin-top: 2px;">%s</div>
      </td>
    </tr>
    <tr>
      <td style="border: 1px solid #222222; padding: 2px 7px; font-size: 8.5pt; line-height: 1.25;">
        <strong>Related SOP:</strong> %s
      </td>
    </tr>
    <tr>
      <td style="border: 1px solid #222222; padding: 2px 7px; font-size: 8.5pt; line-height: 1.25;">
        <strong>Supersedes:</strong> %s
      </td>
      <td style="border: 1px solid #222222; padding: 2px 7px; font-size: 8.5pt; line-height: 1.25;">
        <strong>Issue Date:</strong> %s
      </td>
    </tr>
    <tr>
      <td style="border: 1px solid #222222; padding: 2px 7px; font-size: 8.5pt; line-height: 1.25;">
        <strong>Page:</strong> <span class="pageNumber"></span> of <span class="totalPages"></span>
      </td>
      <td style="border: 1px solid #222222; padding: 2px 7px; font-size: 8.5pt; line-height: 1.25;">
        <strong>Effective Date:</strong> %s
      </td>
    </tr>
  </table>
</div>`,
		r.logoDataURI,
		html.EscapeString(title),
		html.EscapeString(docNo),
		html.EscapeString(revNo),
		html.EscapeString(relatedSOP),
		html.EscapeString(supersedes),
		html.EscapeString(issueDate),
		html.EscapeString(effDate),
	)
}

func (r *Renderer) buildFooterTemplate(in RenderInput) string {
	statusNote := "Controlled Electronic Copy"
	switch in.Status {
	case "PENDING_APPROVAL":
		statusNote = "FOR APPROVAL — UNCONTROLLED DRAFT"
	case "RETURNED":
		statusNote = "RETURNED FOR REVISION"
	case "APPROVED":
		statusNote = "APPROVED — CONTROLLED ELECTRONIC COPY"
	case "SUPERSEDED":
		statusNote = "SUPERSEDED — ARCHIVED COPY"
	}

	padX := "0.65in"
	if strings.EqualFold(strings.TrimSpace(in.DocType), "WIP") {
		padX = "0.45in"
	}

	return fmt.Sprintf(`
<div style="width:100%%; padding: 0 %s; box-sizing: border-box; font-family: Calibri, 'Segoe UI', Arial, sans-serif; display: flex; justify-content: space-between; align-items: center; -webkit-print-color-adjust: exact;">
  <span style="color: #0070C0; font-style: italic; font-size: 9.5pt;">Confidential and Proprietary</span>
  <span style="color: #64748B; font-size: 7.5pt; font-weight: 600; letter-spacing: 0.3px;">%s</span>
</div>`, padX, html.EscapeString(statusNote))
}

func (r *Renderer) buildBodyHTML(in RenderInput) string {
	sigBlock := r.buildSignatoryBlockHTML(in.Signatories, models.NormalizeSignLayout(in.SignLayout))

	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8"/>
<style>
  * { box-sizing: border-box; }
  body {
    margin: 0;
    padding: 0;
    font-family: Calibri, 'Segoe UI', Arial, sans-serif;
    font-size: 10.5pt;
    line-height: 1.45;
    color: #111111;
    -webkit-print-color-adjust: exact;
    print-color-adjust: exact;
  }
  .sop-section-heading {
    margin: 14px 0 6px 0;
    font-size: 10.5pt;
    font-weight: 700;
    color: #111111;
    page-break-after: avoid;
    break-after: avoid;
  }
  .sop-p {
    margin: 0 0 5px 0;
  }
  .sop-spacer {
    margin: 0;
    height: 6px;
    line-height: 6px;
  }
  .sop-inline-img {
    max-width: 100%%;
    height: auto;
    margin: 6px 0;
    display: block;
  }
  table.sop-table {
    width: 100%%;
    border-collapse: collapse;
    margin: 8px 0 12px 0;
    font-size: 9.8pt;
  }
  table.sop-table th,
  table.sop-table td {
    border: 1px solid #333333;
    padding: 5px 7px;
    vertical-align: middle;
  }
  table.sop-table th {
    font-weight: 700;
    text-align: center;
    background: #FFFFFF;
  }
  body.doc-wip table.sop-table thead th {
    background: #BFBFBF;
    color: #111111;
    font-size: 9.8pt;
    padding: 6px 8px;
  }
  body.doc-wip table.sop-table td {
    text-align: center;
    padding: 7px 8px;
  }
  body.doc-wip table.sop-table td .sop-inline-img {
    display: inline-block;
    vertical-align: middle;
    max-height: 120px;
    max-width: 47%%;
    margin: 3px;
    object-fit: contain;
  }
  body.doc-wip table.sop-table td p:only-child .sop-inline-img:only-child {
    max-width: 96%%;
    max-height: 145px;
  }
  body.doc-wip table.sop-table td p {
    margin: 2px 0;
  }
  table.sop-table td p,
  table.sop-table th p {
    margin: 0;
  }
  tr {
    page-break-inside: avoid;
    break-inside: avoid;
  }

  /* Official NKB Signatory & Approval Block */
  .signatory-section {
    margin-top: 22px;
    page-break-inside: avoid;
    break-inside: avoid;
  }
  .signatory-title {
    font-size: 10pt;
    font-weight: 700;
    letter-spacing: 0.5px;
    text-transform: uppercase;
    background: #F8F4EA;
    border: 1px solid #222222;
    border-bottom: none;
    padding: 6px 10px;
    color: #1E293B;
  }
  table.signatory-table {
    width: 100%%;
    border-collapse: collapse;
    table-layout: fixed;
  }
  table.signatory-table td {
    border: 1px solid #222222;
    vertical-align: top;
    padding: 0;
  }
  .sig-role {
    background: #F1F5F9;
    border-bottom: 1px solid #CBD5E1;
    font-size: 8.2pt;
    font-weight: 700;
    text-transform: uppercase;
    letter-spacing: 0.4px;
    padding: 4px 8px;
    text-align: center;
    color: #334155;
  }
  .sig-body {
    padding: 8px 8px 10px 8px;
    text-align: center;
  }
  .sig-img-wrap {
    height: 60px;
    display: flex;
    align-items: center;
    justify-content: center;
    margin-bottom: 4px;
  }
  .sig-img-wrap img {
    max-height: 56px;
    max-width: 165px;
    object-fit: contain;
  }
  .sig-pending {
    font-size: 8.5pt;
    font-style: italic;
    color: #94A3B8;
    border: 1px dashed #CBD5E1;
    padding: 6px 12px;
    border-radius: 4px;
  }
  .sig-returned {
    font-size: 8.5pt;
    font-weight: 700;
    color: #B91C1C;
    background: #FEF2F2;
    border: 1px solid #FECACA;
    padding: 5px 10px;
    border-radius: 4px;
  }
  .sig-line {
    border-top: 1px solid #475569;
    margin: 2px 10px 4px 10px;
  }
  .sig-name {
    font-size: 9.5pt;
    font-weight: 700;
    color: #0F172A;
    line-height: 1.25;
  }
  .sig-position {
    font-size: 8.5pt;
    color: #334155;
    line-height: 1.25;
  }
  .sig-dept {
    font-size: 8pt;
    color: #64748B;
    line-height: 1.2;
  }
  .sig-date {
    margin-top: 4px;
    font-size: 7.6pt;
    color: #0F766E;
    font-weight: 600;
  }
  .sig-date.muted {
    color: #64748B;
    font-weight: 400;
  }

  /* Layout 2: Executive Navy & Gold Cards */
  .sig-exec-wrap {
    margin-top: 26px;
    page-break-inside: avoid;
    break-inside: avoid;
  }
  .sig-exec-banner {
    background: linear-gradient(135deg, #13203B 0%%, #1E2F54 100%%);
    color: #FFFFFF;
    padding: 8px 14px;
    border-radius: 6px 6px 0 0;
    border-bottom: 3px solid #C59B3B;
    display: flex;
    justify-content: space-between;
    align-items: center;
  }
  .sig-exec-title {
    font-size: 9pt;
    font-weight: 700;
    letter-spacing: 0.7px;
    text-transform: uppercase;
  }
  .sig-exec-badge {
    font-size: 7.2pt;
    font-weight: 700;
    letter-spacing: 0.5px;
    color: #F8E3A3;
    border: 1px solid rgba(248, 227, 163, 0.45);
    padding: 2px 8px;
    border-radius: 999px;
    text-transform: uppercase;
  }
  .sig-exec-grid {
    display: flex;
    flex-wrap: wrap;
    gap: 10px;
    padding: 12px;
    background: #F8F9FC;
    border: 1px solid #D6DCE8;
    border-top: none;
    border-radius: 0 0 6px 6px;
  }
  .sig-exec-card {
    flex: 1 1 28%%;
    min-width: 170px;
    background: #FFFFFF;
    border: 1px solid #DCE3EE;
    border-top: 3px solid #1E2F54;
    border-radius: 6px;
    padding: 10px 10px 11px;
    text-align: center;
    box-shadow: 0 1px 3px rgba(15, 23, 42, 0.05);
  }
  .sig-exec-card.is-final {
    border-top-color: #B58932;
    background: #FFFDF8;
  }
  .sig-exec-role {
    font-size: 7.6pt;
    font-weight: 800;
    letter-spacing: 0.5px;
    text-transform: uppercase;
    color: #1E2F54;
    margin-bottom: 6px;
  }
  .sig-exec-card.is-final .sig-exec-role {
    color: #946D22;
  }
  .sig-exec-stamp {
    display: inline-block;
    margin-top: 5px;
    font-size: 7.2pt;
    font-weight: 700;
    color: #0F766E;
    background: #ECFDF5;
    border: 1px solid #A7F3D0;
    padding: 2px 8px;
    border-radius: 999px;
  }
  .sig-exec-stamp.muted {
    color: #64748B;
    background: #F1F5F9;
    border-color: #CBD5E1;
    font-weight: 500;
  }
  .sig-exec-stamp.err {
    color: #B91C1C;
    background: #FEF2F2;
    border-color: #FECACA;
  }

  /* Layout 3: ISO Controlled Horizontal Audit Table */
  .sig-iso-wrap {
    margin-top: 26px;
    page-break-inside: avoid;
    break-inside: avoid;
  }
  .sig-iso-table {
    width: 100%%;
    border-collapse: collapse;
    border: 1.5px solid #1E293B;
    font-size: 9pt;
  }
  .sig-iso-table th {
    background: #1E293B;
    color: #FFFFFF;
    font-size: 8pt;
    font-weight: 700;
    text-transform: uppercase;
    letter-spacing: 0.5px;
    padding: 6px 9px;
    border: 1px solid #334155;
    text-align: left;
  }
  .sig-iso-table td {
    border: 1px solid #94A3B8;
    padding: 6px 9px;
    vertical-align: middle;
  }
  .sig-iso-table tr.is-final td {
    background: #FFFBF0;
  }
  .sig-iso-role {
    font-weight: 700;
    font-size: 8.2pt;
    text-transform: uppercase;
    color: #1E293B;
  }
  .sig-iso-table tr.is-final .sig-iso-role {
    color: #946D22;
  }
  .sig-iso-img {
    height: 44px;
    display: flex;
    align-items: center;
    justify-content: center;
  }
  .sig-iso-img img {
    max-height: 42px;
    max-width: 140px;
    object-fit: contain;
  }

  /* Layout 4: Minimalist Executive Clean Lines */
  .sig-min-wrap {
    margin-top: 30px;
    page-break-inside: avoid;
    break-inside: avoid;
  }
  .sig-min-head {
    font-size: 8.2pt;
    font-weight: 700;
    letter-spacing: 1px;
    text-transform: uppercase;
    color: #475569;
    border-bottom: 1.5px solid #B58932;
    padding-bottom: 4px;
    margin-bottom: 14px;
  }
  .sig-min-grid {
    display: flex;
    flex-wrap: wrap;
    gap: 20px 26px;
  }
  .sig-min-item {
    flex: 1 1 28%%;
    min-width: 170px;
    text-align: left;
  }
  .sig-min-role {
    font-size: 7.5pt;
    font-weight: 700;
    letter-spacing: 0.7px;
    text-transform: uppercase;
    color: #64748B;
    margin-bottom: 4px;
  }
  .sig-min-item.is-final .sig-min-role {
    color: #946D22;
  }
  .sig-min-img {
    height: 54px;
    display: flex;
    align-items: flex-end;
    justify-content: flex-start;
    padding-bottom: 3px;
  }
  .sig-min-img img {
    max-height: 50px;
    max-width: 165px;
    object-fit: contain;
  }
  .sig-min-rule {
    border-top: 1px solid #1E293B;
    margin: 2px 0 5px 0;
  }
  .sig-min-item.is-final .sig-min-rule {
    border-top: 1.5px solid #B58932;
  }
</style>
</head>
<body class="%s">
  <div class="sop-body-content">
    %s
  </div>
  %s
</body>
</html>`, bodyClass(in.DocType), in.BodyHTML, sigBlock)
}

func bodyClass(docType string) string {
	if strings.EqualFold(strings.TrimSpace(docType), "WIP") {
		return "doc-wip"
	}
	return "doc-sop"
}

func (r *Renderer) buildSignatoryBlockHTML(sigs []Signatory, layout string) string {
	if len(sigs) == 0 {
		return ""
	}
	switch models.NormalizeSignLayout(layout) {
	case models.SignLayoutExecutiveNavyGold:
		return r.buildSignatoryExecutiveHTML(sigs)
	case models.SignLayoutISOTableRows:
		return r.buildSignatoryISORowsHTML(sigs)
	case models.SignLayoutMinimalClean:
		return r.buildSignatoryMinimalHTML(sigs)
	default:
		return r.buildSignatoryClassicHTML(sigs)
	}
}

func (r *Renderer) renderSigGraphic(s Signatory) string {
	switch s.Status {
	case "SIGNED", "APPROVED":
		if dataURI := r.loadSignatureDataURI(s.SignaturePath); dataURI != "" {
			return fmt.Sprintf(`<img src="%s" alt="E-Signature"/>`, dataURI)
		}
		return `<span style="font-size:8.5pt;font-weight:700;color:#0F766E;">&#10003; DIGITALLY APPROVED</span>`
	case "RETURNED":
		return `<span class="sig-returned">RETURNED FOR REVISION</span>`
	default:
		return `<span class="sig-pending">Pending Signature</span>`
	}
}

func (r *Renderer) buildSignatoryClassicHTML(sigs []Signatory) string {
	colsPerRow := 3
	if len(sigs) == 1 {
		colsPerRow = 1
	} else if len(sigs) == 2 || len(sigs) == 4 {
		colsPerRow = 2
	}

	var b bytes.Buffer
	b.WriteString(`<div class="signatory-section">`)
	b.WriteString(`<div class="signatory-title">Document Preparation &amp; Approval Signatories</div>`)
	b.WriteString(`<table class="signatory-table">`)

	for i := 0; i < len(sigs); i += colsPerRow {
		b.WriteString(`<tr>`)
		for c := 0; c < colsPerRow; c++ {
			idx := i + c
			if idx >= len(sigs) {
				b.WriteString(`<td style="background:#FAFAFA;"></td>`)
				continue
			}
			s := sigs[idx]
			b.WriteString(`<td>`)
			roleStyle := ""
			if strings.Contains(strings.ToUpper(s.RoleLabel), "FINAL") {
				roleStyle = ` style="background:#FDF8EC; color:#946D22; border-bottom-color:#EAD7AD;"`
			}
			b.WriteString(fmt.Sprintf(`<div class="sig-role"%s>%s</div>`, roleStyle, html.EscapeString(s.RoleLabel)))
			b.WriteString(`<div class="sig-body">`)
			b.WriteString(`<div class="sig-img-wrap">` + r.renderSigGraphic(s) + `</div>`)
			b.WriteString(`<div class="sig-line"></div>`)
			b.WriteString(fmt.Sprintf(`<div class="sig-name">%s</div>`, html.EscapeString(models.FormatProperName(s.FullName))))
			b.WriteString(fmt.Sprintf(`<div class="sig-position">%s</div>`, html.EscapeString(models.FormatProperPosition(s.Position))))
			if (s.Status == "SIGNED" || s.Status == "APPROVED") && s.SignedAt != "" {
				b.WriteString(fmt.Sprintf(`<div class="sig-date">Signed: %s</div>`, html.EscapeString(s.SignedAt)))
			} else if s.Status == "RETURNED" && s.SignedAt != "" {
				b.WriteString(fmt.Sprintf(`<div class="sig-date" style="color:#B91C1C;">Returned: %s</div>`, html.EscapeString(s.SignedAt)))
			} else {
				b.WriteString(`<div class="sig-date muted">Awaiting Approval</div>`)
			}
			b.WriteString(`</div></td>`)
		}
		b.WriteString(`</tr>`)
	}

	b.WriteString(`</table></div>`)
	return b.String()
}

func (r *Renderer) buildSignatoryExecutiveHTML(sigs []Signatory) string {
	var b bytes.Buffer
	b.WriteString(`<div class="sig-exec-wrap">`)
	b.WriteString(`<div class="sig-exec-banner"><span class="sig-exec-title">Document Preparation &amp; Approval Signatories</span><span class="sig-exec-badge">NKB Verified E-Sign</span></div>`)
	b.WriteString(`<div class="sig-exec-grid">`)
	for _, s := range sigs {
		finalCls := ""
		if strings.Contains(strings.ToUpper(s.RoleLabel), "FINAL") {
			finalCls = " is-final"
		}
		b.WriteString(`<div class="sig-exec-card` + finalCls + `">`)
		b.WriteString(fmt.Sprintf(`<div class="sig-exec-role">%s</div>`, html.EscapeString(s.RoleLabel)))
		b.WriteString(`<div class="sig-img-wrap">` + r.renderSigGraphic(s) + `</div>`)
		b.WriteString(`<div class="sig-line"></div>`)
		b.WriteString(fmt.Sprintf(`<div class="sig-name">%s</div>`, html.EscapeString(models.FormatProperName(s.FullName))))
		b.WriteString(fmt.Sprintf(`<div class="sig-position">%s</div>`, html.EscapeString(models.FormatProperPosition(s.Position))))
		if (s.Status == "SIGNED" || s.Status == "APPROVED") && s.SignedAt != "" {
			b.WriteString(fmt.Sprintf(`<div class="sig-exec-stamp">&#10003; Signed: %s</div>`, html.EscapeString(s.SignedAt)))
		} else if s.Status == "RETURNED" && s.SignedAt != "" {
			b.WriteString(fmt.Sprintf(`<div class="sig-exec-stamp err">Returned: %s</div>`, html.EscapeString(s.SignedAt)))
		} else {
			b.WriteString(`<div class="sig-exec-stamp muted">Awaiting Approval</div>`)
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(`</div></div>`)
	return b.String()
}

func (r *Renderer) buildSignatoryISORowsHTML(sigs []Signatory) string {
	var b bytes.Buffer
	b.WriteString(`<div class="sig-iso-wrap">`)
	b.WriteString(`<table class="sig-iso-table">`)
	b.WriteString(`<thead><tr><th style="width:20%;">Role</th><th style="width:32%;">Name &amp; Position</th><th style="width:26%; text-align:center;">Official E-Signature</th><th style="width:22%;">Date &amp; Status</th></tr></thead><tbody>`)
	for _, s := range sigs {
		trCls := ""
		if strings.Contains(strings.ToUpper(s.RoleLabel), "FINAL") {
			trCls = ` class="is-final"`
		}
		b.WriteString(`<tr` + trCls + `>`)
		b.WriteString(fmt.Sprintf(`<td><div class="sig-iso-role">%s</div></td>`, html.EscapeString(s.RoleLabel)))
		b.WriteString(fmt.Sprintf(`<td><div class="sig-name">%s</div><div class="sig-position">%s</div></td>`,
			html.EscapeString(models.FormatProperName(s.FullName)),
			html.EscapeString(models.FormatProperPosition(s.Position))))
		b.WriteString(`<td><div class="sig-iso-img">` + r.renderSigGraphic(s) + `</div></td>`)
		if (s.Status == "SIGNED" || s.Status == "APPROVED") && s.SignedAt != "" {
			b.WriteString(fmt.Sprintf(`<td><div class="sig-date" style="margin-top:0;">&#10003; Signed</div><div style="font-size:8pt;color:#334155;">%s</div></td>`, html.EscapeString(s.SignedAt)))
		} else if s.Status == "RETURNED" && s.SignedAt != "" {
			b.WriteString(fmt.Sprintf(`<td><div class="sig-date" style="margin-top:0;color:#B91C1C;">Returned</div><div style="font-size:8pt;color:#334155;">%s</div></td>`, html.EscapeString(s.SignedAt)))
		} else {
			b.WriteString(`<td><div class="sig-date muted" style="margin-top:0;">Awaiting Approval</div></td>`)
		}
		b.WriteString(`</tr>`)
	}
	b.WriteString(`</tbody></table></div>`)
	return b.String()
}

func (r *Renderer) buildSignatoryMinimalHTML(sigs []Signatory) string {
	var b bytes.Buffer
	b.WriteString(`<div class="sig-min-wrap">`)
	b.WriteString(`<div class="sig-min-head">Document Preparation &amp; Approval Signatories</div>`)
	b.WriteString(`<div class="sig-min-grid">`)
	for _, s := range sigs {
		finalCls := ""
		if strings.Contains(strings.ToUpper(s.RoleLabel), "FINAL") {
			finalCls = " is-final"
		}
		b.WriteString(`<div class="sig-min-item` + finalCls + `">`)
		b.WriteString(fmt.Sprintf(`<div class="sig-min-role">%s</div>`, html.EscapeString(s.RoleLabel)))
		b.WriteString(`<div class="sig-min-img">` + r.renderSigGraphic(s) + `</div>`)
		b.WriteString(`<div class="sig-min-rule"></div>`)
		b.WriteString(fmt.Sprintf(`<div class="sig-name">%s</div>`, html.EscapeString(models.FormatProperName(s.FullName))))
		b.WriteString(fmt.Sprintf(`<div class="sig-position">%s</div>`, html.EscapeString(models.FormatProperPosition(s.Position))))
		if (s.Status == "SIGNED" || s.Status == "APPROVED") && s.SignedAt != "" {
			b.WriteString(fmt.Sprintf(`<div class="sig-date">Signed: %s</div>`, html.EscapeString(s.SignedAt)))
		} else if s.Status == "RETURNED" && s.SignedAt != "" {
			b.WriteString(fmt.Sprintf(`<div class="sig-date" style="color:#B91C1C;">Returned: %s</div>`, html.EscapeString(s.SignedAt)))
		} else {
			b.WriteString(`<div class="sig-date muted">Awaiting Approval</div>`)
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(`</div></div>`)
	return b.String()
}

func (r *Renderer) loadSignatureDataURI(filename string) string {
	if filename == "" {
		return ""
	}
	clean := filepath.Base(filename)
	full := filepath.Join(r.signDir, clean)
	raw, err := os.ReadFile(full)
	if err != nil || len(raw) == 0 {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
}
