package workflow_test

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"nkb-sop-system/internal/auth"
	"nkb-sop-system/internal/config"
	"nkb-sop-system/internal/db"
	"nkb-sop-system/internal/docx"
	"nkb-sop-system/internal/models"
	"nkb-sop-system/internal/pdfengine"
	"nkb-sop-system/internal/signature"
	"nkb-sop-system/internal/workflow"
	"nkb-sop-system/web"
)

func makeTestSignaturePNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 200, 80))
	// Fill white background
	for y := 0; y < 80; y++ {
		for x := 0; x < 200; x++ {
			img.Set(x, y, color.RGBA{255, 255, 255, 255})
		}
	}
	// Draw dark ink signature stroke
	for x := 25; x < 175; x++ {
		y := 40 + (x%17 - 8)
		for dy := -2; dy <= 2; dy++ {
			img.Set(x, y+dy, color.RGBA{15, 23, 42, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeUnofficialDocx(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("word/document.xml")
	_, _ = w.Write([]byte(`<?xml version="1.0"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Random unofficial Word document</w:t></w:r></w:p></w:body></w:document>`))
	_ = zw.Close()
	return buf.Bytes()
}

func TestEndToEndSOPWorkflowAndCopyIsolation(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("SOP_DATA_DIR", tmp)

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if cfg.BrowserPath == "" {
		t.Skip("headless browser not available in environment")
	}

	conn, err := db.Open(cfg.DBPath)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer conn.Close()

	logoPNG, err := web.Assets.ReadFile("static/img/nkb-logo.png")
	if err != nil {
		t.Fatalf("read logo: %v", err)
	}

	authSvc := auth.NewService(conn, false)
	renderer := pdfengine.NewRenderer(cfg.BrowserPath, cfg.SignDir, logoPNG)
	wf := workflow.NewService(conn, renderer, cfg.UploadDir, cfg.PDFDir)

	// 1. Verify Official Template Generation & Strict Validation
	officialDocx, err := docx.GenerateOfficialTemplate(logoPNG, docx.TemplateDefaults{
		Title:         "SUPPLIER QUALIFICATION AND EVALUATION PROCEDURE",
		DocNo:         "SOP-PUR-001",
		RevisionNo:    "00",
		Supersedes:    "nil",
		EffectiveDate: "November 19, 2026",
	})
	if err != nil {
		t.Fatalf("GenerateOfficialTemplate: %v", err)
	}
	if _, err := docx.ValidateOfficialTemplate(officialDocx); err != nil {
		t.Fatalf("expected official template to pass validation, got: %v", err)
	}
	if _, err := docx.ValidateOfficialTemplate(makeUnofficialDocx(t)); err == nil {
		t.Fatalf("expected unofficial docx to be REJECTED, but it passed")
	}

	// 2. Create isolated test users inside temp DB (production DB seeds Admin only!)
	passHash, _ := auth.HashPassword("Test@2026")
	createUser := func(empNo, name, email, pos, role string, isAp int) *models.User {
		_, err := conn.Exec(`
			INSERT INTO users (employee_no, full_name, email, password_hash, position, department_id, role, is_approver, is_active)
			VALUES (?, ?, ?, ?, ?, 1, ?, ?, 1)
		`, empNo, name, email, passHash, pos, role, isAp)
		if err != nil {
			t.Fatalf("create test user %s: %v", email, err)
		}
		u, err := authSvc.GetUserByEmail(email)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}

	sender := createUser("T-001", "Carlo Mendoza", "sender@test.local", "Purchasing Specialist", "staff", 0)
	approver := createUser("T-002", "Maria Clara Santos", "qa.head@test.local", "QA Department Head", "dept_head", 1)
	finalApprover := createUser("T-003", "Elena Bautista", "plant.mgr@test.local", "Plant Manager", "dept_head", 1)
	qcStaff := createUser("T-004", "Angela Villanueva", "qc.staff@test.local", "QC Analyst", "staff", 0)
	whStaff := createUser("T-005", "Mark Ramos", "wh.staff@test.local", "Warehouse Supervisor", "staff", 0)

	// 3. Setup E-Signatures (auto-removing white background -> transparent PNG)
	sigPNG := makeTestSignaturePNG(t)
	senderSig, err := signature.ProcessUploadedImage(bytes.NewReader(sigPNG), cfg.SignDir, sender.ID)
	if err != nil {
		t.Fatalf("process sender sig: %v", err)
	}
	_, _ = conn.Exec(`UPDATE users SET signature_path = ? WHERE id = ?`, senderSig, sender.ID)
	sender.SignaturePath = senderSig

	approverSig, err := signature.ProcessUploadedImage(bytes.NewReader(sigPNG), cfg.SignDir, approver.ID)
	if err != nil {
		t.Fatalf("process approver sig: %v", err)
	}
	_, _ = conn.Exec(`UPDATE users SET signature_path = ? WHERE id = ?`, approverSig, approver.ID)
	approver.SignaturePath = approverSig

	finalSig, err := signature.ProcessUploadedImage(bytes.NewReader(sigPNG), cfg.SignDir, finalApprover.ID)
	if err != nil {
		t.Fatalf("process final approver sig: %v", err)
	}
	_, _ = conn.Exec(`UPDATE users SET signature_path = ? WHERE id = ?`, finalSig, finalApprover.ID)
	finalApprover.SignaturePath = finalSig

	// 4. Submit with unofficial docx -> MUST FAIL
	_, err = wf.SubmitSOP(sender, workflow.SubmitInput{
		DocNo:           "SOP-BAD-001",
		Title:           "BAD FORM",
		FileName:        "random.docx",
		FileBytes:       makeUnofficialDocx(t),
		ApproverIDs:     []int64{approver.ID},
		FinalApproverID: finalApprover.ID,
	})
	if err == nil {
		t.Fatalf("expected unofficial docx submission to fail")
	}

	// 5. Submit with Official NKB Template -> Checked Approver + Final Approver!
	sop, err := wf.SubmitSOP(sender, workflow.SubmitInput{
		DocNo:           "SOP-PUR-001",
		Title:           "SUPPLIER QUALIFICATION AND EVALUATION PROCEDURE",
		RevisionNo:      "00",
		Supersedes:      "nil",
		EffectiveDate:   "November 19, 2026",
		ReasonOfChanges: "Initial issue",
		FileName:        "NKB_Official_SOP_Form.docx",
		FileBytes:       officialDocx,
		ApproverIDs:     []int64{approver.ID},
		FinalApproverID: finalApprover.ID,
	})
	if err != nil {
		t.Fatalf("SubmitSOP failed: %v", err)
	}
	if sop.Status != models.SOPStatusPending {
		t.Fatalf("expected PENDING_APPROVAL, got %s", sop.Status)
	}
	if sop.IssueDate == "" {
		t.Fatalf("expected IssueDate to be automatically set on submission")
	}
	if sop.EffectiveDate != "" {
		t.Fatalf("expected EffectiveDate to remain blank until Final Approval, got %q", sop.EffectiveDate)
	}
	if _, err := os.Stat(filepath.Join(cfg.PDFDir, sop.CurrentPDFPath)); err != nil {
		t.Fatalf("expected generated PDF file on disk: %v", err)
	}

	// All company users can view SOPs, while only the active assigned Approver can sign/approve!
	if ok, _ := wf.CanUserAccessSOP(qcStaff, sop.ID); !ok {
		t.Fatalf("expected QC Staff to have company-wide view access to SOP")
	}
	if ok, _ := wf.CanUserAccessSOP(whStaff, sop.ID); !ok {
		t.Fatalf("expected Warehouse Staff to have company-wide view access to SOP")
	}
	if _, err := wf.ApproveSOP(whStaff, sop.ID, "Unauthorized", "", "127.0.0.1"); err == nil {
		t.Fatalf("expected non-assigned user to be blocked from signing/approving")
	}

	// 6. Approver DISAPPROVES / RETURNS SOP -> MUST RETURN TO SENDER
	returnedSOP, err := wf.ReturnSOP(approver, sop.ID, "Please add Halal supplier verification clause in Section 6.2.3.", "127.0.0.1")
	if err != nil {
		t.Fatalf("ReturnSOP failed: %v", err)
	}
	if returnedSOP.Status != models.SOPStatusReturned {
		t.Fatalf("expected RETURNED, got %s", returnedSOP.Status)
	}
	returnedList, _ := wf.ListSOPsForUser(sender, "my_returned", "")
	if len(returnedList) != 1 || returnedList[0].ID != sop.ID {
		t.Fatalf("expected returned SOP to appear in sender's Returned list")
	}

	// 7. Sender RE-SUBMITS revised official Word file -> BACK TO APPROVER
	resubmitted, err := wf.ResubmitSOP(sender, sop.ID, workflow.SubmitInput{
		FileName:  "NKB_Official_SOP_Form_Revised.docx",
		FileBytes: officialDocx,
	})
	if err != nil {
		t.Fatalf("ResubmitSOP failed: %v", err)
	}
	if resubmitted.Status != models.SOPStatusPending {
		t.Fatalf("expected PENDING_APPROVAL after resubmit, got %s", resubmitted.Status)
	}

	// 8. Step 1 Approver (QA Dept Head) signs -> Still PENDING_APPROVAL waiting for Final Approver!
	step1SOP, err := wf.ApproveSOP(approver, sop.ID, "QA reviewed and approved.", "", "127.0.0.1")
	if err != nil {
		t.Fatalf("Step 1 ApproveSOP failed: %v", err)
	}
	if step1SOP.Status != models.SOPStatusPending {
		t.Fatalf("expected PENDING_APPROVAL until Final Approver signs, got %s", step1SOP.Status)
	}

	// 9. Final Approver (Plant Manager) signs -> Now APPROVED & distributed!
	approvedSOP, err := wf.ApproveSOP(finalApprover, sop.ID, "Final approval granted.", "", "127.0.0.1")
	if err != nil {
		t.Fatalf("Final ApproveSOP failed: %v", err)
	}
	if approvedSOP.Status != models.SOPStatusApproved {
		t.Fatalf("expected APPROVED after Final Approver signs, got %s", approvedSOP.Status)
	}
	if approvedSOP.IssueDate == "" {
		t.Fatalf("expected IssueDate to remain set from submission")
	}
	if approvedSOP.EffectiveDate == "" {
		t.Fatalf("expected EffectiveDate to be auto-stamped upon final approval")
	}

	// Verify Sender's Approved list contains it
	senderApproved, _ := wf.ListSOPsForUser(sender, "my_approved", "")
	if len(senderApproved) != 1 || senderApproved[0].ID != sop.ID {
		t.Fatalf("expected SOP in sender's Approved list")
	}

	// Verify COMPANY-WIDE VISIBILITY: ALL registered users can view SOPs across the company!
	if ok, _ := wf.CanUserAccessSOP(approver, sop.ID); !ok {
		t.Fatalf("expected approver to have access")
	}
	if ok, _ := wf.CanUserAccessSOP(finalApprover, sop.ID); !ok {
		t.Fatalf("expected final approver to have access")
	}
	if ok, _ := wf.CanUserAccessSOP(qcStaff, sop.ID); !ok {
		t.Fatalf("expected QC Staff to have company-wide view access to SOP")
	}
	if ok, _ := wf.CanUserAccessSOP(whStaff, sop.ID); !ok {
		t.Fatalf("expected Warehouse Staff to have company-wide view access to SOP")
	}
	whList, _ := wf.ListSOPsForUser(whStaff, "sop", "")
	if len(whList) != 1 || whList[0].ID != sop.ID {
		t.Fatalf("expected Warehouse Staff to see company SOP in SOP Library, got %d", len(whList))
	}

	// 10. Upload Previous SOP (.pdf) -> Immediately APPROVED (no approval needed!) & strict copy isolation
	fakePDF := []byte("%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n")
	prevSOP, err := wf.SubmitPreviousSOP(sender, workflow.SubmitPreviousInput{
		DocNo:         "SOP-OLD-001",
		Title:         "LEGACY WAREHOUSE RECEIVING SOP",
		RevisionNo:    "02",
		IssueDate:     "January 10, 2024",
		EffectiveDate: "January 15, 2024",
		FileName:      "SOP-OLD-001.pdf",
		FileBytes:     fakePDF,
		TargetUserIDs: []int64{qcStaff.ID},
		IPAddress:     "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("SubmitPreviousSOP failed: %v", err)
	}
	if prevSOP.Status != models.SOPStatusApproved || !prevSOP.IsPrevious || len(prevSOP.Approvals) != 0 {
		t.Fatalf("expected immediately APPROVED Previous SOP with 0 approvals, got status=%s prev=%v ap=%d",
			prevSOP.Status, prevSOP.IsPrevious, len(prevSOP.Approvals))
	}
	if ok, _ := wf.CanUserAccessSOP(qcStaff, prevSOP.ID); !ok {
		t.Fatalf("expected QC Staff to have access to Previous SOP")
	}
	if ok, _ := wf.CanUserAccessSOP(whStaff, prevSOP.ID); !ok {
		t.Fatalf("expected Warehouse Staff to have company-wide view access to Previous SOP")
	}
	// Notify Warehouse Staff directly as well
	if err := wf.AddRecipientsToPreviousSOP(sender, prevSOP.ID, []int64{whStaff.ID}, "127.0.0.1"); err != nil {
		t.Fatalf("AddRecipientsToPreviousSOP failed: %v", err)
	}

	// 11. Official WIP (Work Instruction Procedures) Template Validation & Landscape PDF Rendering
	wipDocx, err := docx.GenerateOfficialWIPTemplate(logoPNG, docx.WIPTemplateDefaults{
		Title:      "GOWNING",
		DocNo:      "WIP-PROD-02",
		RelatedSOP: "SOP-PROD-02 Rev.01",
		RevisionNo: "00",
		Supersedes: "nil",
	})
	if err != nil {
		t.Fatalf("GenerateOfficialWIPTemplate failed: %v", err)
	}
	if _, err := docx.ValidateOfficialWIPTemplate(wipDocx); err != nil {
		t.Fatalf("expected official WIP template to pass validation, got: %v", err)
	}
	// Uploading SOP template as WIP MUST BE REJECTED!
	if _, err := docx.ValidateOfficialWIPTemplate(officialDocx); err == nil {
		t.Fatalf("expected SOP template uploaded as WIP to be REJECTED")
	}
	// Uploading WIP template as SOP MUST BE REJECTED!
	if _, err := docx.ValidateOfficialTemplate(wipDocx); err == nil {
		t.Fatalf("expected WIP template uploaded as SOP to be REJECTED")
	}

	wip, err := wf.SubmitSOP(sender, workflow.SubmitInput{
		DocType:         models.DocTypeWIP,
		DocNo:           "WIP-PROD-02",
		RelatedSOP:      "SOP-PROD-02 Rev.01",
		Title:           "GOWNING",
		RevisionNo:      "00",
		Supersedes:      "nil",
		FileName:        "NKB_Official_WIP_Form.docx",
		FileBytes:       wipDocx,
		ApproverIDs:     []int64{approver.ID},
		FinalApproverID: finalApprover.ID,
	})
	if err != nil {
		t.Fatalf("SubmitSOP (WIP) failed: %v", err)
	}
	if !wip.IsWIP() || wip.RelatedSOP != "SOP-PROD-02 Rev.01" {
		t.Fatalf("expected WIP with RelatedSOP, got type=%s related=%s", wip.DocType, wip.RelatedSOP)
	}
	if _, err := os.Stat(filepath.Join(cfg.PDFDir, wip.CurrentPDFPath)); err != nil {
		t.Fatalf("expected generated Landscape WIP PDF on disk: %v", err)
	}

	// 12. Admin Visibility: Admin sees ALL SOPs & WIPs even when NOT selected as Approver or Recipient!
	admin, err := authSvc.GetUserByEmail("admin@nkb.local")
	if err != nil {
		t.Fatal(err)
	}
	adminAll, err := wf.ListSOPsForUser(admin, "my_dept", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(adminAll) != 3 {
		t.Fatalf("expected Admin to see ALL 3 documents (SOP, Previous SOP, Pending WIP) even though not sent to Admin, got %d", len(adminAll))
	}
	if ok, _ := wf.CanUserAccessSOP(admin, wip.ID); !ok {
		t.Fatalf("expected Admin to have access to WIP even when not sent to Admin")
	}

	// 13. Separated Libraries (SOP, WIP, Previous SOP, Previous WIP must NEVER mix!)
	prevWIP, err := wf.SubmitPreviousSOP(sender, workflow.SubmitPreviousInput{
		DocType:       models.DocTypeWIP,
		DocNo:         "WIP-OLD-001",
		RelatedSOP:    "SOP-OLD-001",
		Title:         "LEGACY GOWNING WIP",
		RevisionNo:    "01",
		FileName:      "WIP-OLD-001.pdf",
		FileBytes:     fakePDF,
		TargetUserIDs: []int64{qcStaff.ID},
		IPAddress:     "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("SubmitPreviousSOP (WIP) failed: %v", err)
	}
	adminSOPs, _ := wf.ListSOPsForUser(admin, "sop", "")
	adminWIPs, _ := wf.ListSOPsForUser(admin, "wip", "")
	adminPrevSOPs, _ := wf.ListSOPsForUser(admin, "previous_sop", "")
	adminPrevWIPs, _ := wf.ListSOPsForUser(admin, "previous_wip", "")
	if len(adminSOPs) != 1 || adminSOPs[0].ID != sop.ID {
		t.Fatalf("expected exactly 1 active SOP in 'sop' library, got %d", len(adminSOPs))
	}
	if len(adminWIPs) != 1 || adminWIPs[0].ID != wip.ID {
		t.Fatalf("expected exactly 1 active WIP in 'wip' library, got %d", len(adminWIPs))
	}
	if len(adminPrevSOPs) != 1 || adminPrevSOPs[0].ID != prevSOP.ID {
		t.Fatalf("expected exactly 1 Previous SOP in 'previous_sop' library, got %d", len(adminPrevSOPs))
	}
	if len(adminPrevWIPs) != 1 || adminPrevWIPs[0].ID != prevWIP.ID {
		t.Fatalf("expected exactly 1 Previous WIP in 'previous_wip' library, got %d", len(adminPrevWIPs))
	}

	// Non-admin user (whStaff) also sees the exact same separated company-wide libraries!
	whWIPs, _ := wf.ListSOPsForUser(whStaff, "wip", "")
	whPrevWIPs, _ := wf.ListSOPsForUser(whStaff, "previous_wip", "")
	if len(whWIPs) != 1 || whWIPs[0].ID != wip.ID {
		t.Fatalf("expected Warehouse Staff to see company WIP in 'wip' library, got %d", len(whWIPs))
	}
	if len(whPrevWIPs) != 1 || whPrevWIPs[0].ID != prevWIP.ID {
		t.Fatalf("expected Warehouse Staff to see company Previous WIP in 'previous_wip' library, got %d", len(whPrevWIPs))
	}

	// 14. Revise Approved SOP -> Route to Approver & Final Approver -> Old Rev.00 auto-archives to Previous SOP!
	parentID := sop.ID
	revisedSOP, err := wf.SubmitSOP(sender, workflow.SubmitInput{
		DocType:         models.DocTypeSOP,
		DocNo:           sop.DocNo,
		Title:           sop.Title + " (Revised)",
		RevisionNo:      models.NextRevisionNo(sop.RevisionNo),
		Supersedes:      sop.DocNo + " Rev." + sop.RevisionNo,
		ReasonOfChanges: "Annual compliance update",
		ParentSOPID:     &parentID,
		FileName:        "NKB_Official_SOP_Rev01.docx",
		FileBytes:       officialDocx,
		ApproverIDs:     []int64{approver.ID},
		FinalApproverID: finalApprover.ID,
	})
	if err != nil {
		t.Fatalf("SubmitSOP (Revision) failed: %v", err)
	}
	if revisedSOP.RevisionNo != "01" {
		t.Fatalf("expected auto-incremented revision 01, got %s", revisedSOP.RevisionNo)
	}
	if _, err := wf.ApproveSOP(approver, revisedSOP.ID, "Rev01 QA OK", "", "127.0.0.1"); err != nil {
		t.Fatalf("Rev01 step 1 approve failed: %v", err)
	}
	if _, err := wf.ApproveSOP(finalApprover, revisedSOP.ID, "Rev01 Final OK", "", "127.0.0.1"); err != nil {
		t.Fatalf("Rev01 final approve failed: %v", err)
	}
	// Old Rev.00 should now be SUPERSEDED & automatically in previous_sop, while Rev.01 is the sole active SOP!
	afterSOPs, _ := wf.ListSOPsForUser(admin, "sop", "")
	afterPrevSOPs, _ := wf.ListSOPsForUser(admin, "previous_sop", "")
	if len(afterSOPs) != 1 || afterSOPs[0].ID != revisedSOP.ID {
		t.Fatalf("expected Rev01 as sole active SOP after revision approval, got %d", len(afterSOPs))
	}
	if len(afterPrevSOPs) != 2 {
		t.Fatalf("expected 2 records in Previous SOP (legacy + superseded Rev00), got %d", len(afterPrevSOPs))
	}
}
