package workflow

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"nkb-sop-system/internal/auth"
	"nkb-sop-system/internal/docx"
	"nkb-sop-system/internal/models"
	"nkb-sop-system/internal/pdfengine"
)

var (
	ErrNoSignature        = errors.New("you must set up your E-Signature in your Profile before submitting or signing an SOP")
	ErrNoApprovers        = errors.New("please select at least one Approver or a Final Approver")
	ErrNoFinalApprover    = errors.New("please select a Final Approver from the User list")
	ErrNoTargets          = errors.New("please select at least one recipient user for this SOP")
	ErrNotAllowed         = errors.New("you do not have permission to view or access this SOP")
	ErrNotCurrentApprover = errors.New("you are not the current active Approver for this SOP")
	ErrInvalidPIN         = errors.New("invalid Signing PIN — please try again")
	ErrRemarksRequired    = errors.New("remarks are required when disapproving or returning an SOP for revision")
	ErrNotReturned        = errors.New("this SOP is not currently in Returned status")
)

type Service struct {
	db        *sql.DB
	renderer  *pdfengine.Renderer
	uploadDir string
	pdfDir    string
}

func NewService(db *sql.DB, renderer *pdfengine.Renderer, uploadDir, pdfDir string) *Service {
	return &Service{
		db:        db,
		renderer:  renderer,
		uploadDir: uploadDir,
		pdfDir:    pdfDir,
	}
}

type SubmitInput struct {
	DocType         string // "SOP" or "WIP"
	DocNo           string
	RelatedSOP      string
	Title           string
	RevisionNo      string
	Supersedes      string
	EffectiveDate   string
	ReasonOfChanges string
	SignLayout      string
	ParentSOPID     *int64
	FileName        string
	FileBytes       []byte
	ApproverIDs     []int64
	FinalApproverID int64
	TargetDeptIDs   []int64
	TargetUserIDs   []int64
	IPAddress       string
}

func (s *Service) SubmitSOP(sender *models.User, in SubmitInput) (*models.SOP, error) {
	if !sender.HasSignature() {
		return nil, ErrNoSignature
	}
	if in.FinalApproverID <= 0 {
		return nil, ErrNoFinalApprover
	}

	docType := models.DocTypeSOP
	if strings.EqualFold(strings.TrimSpace(in.DocType), models.DocTypeWIP) {
		docType = models.DocTypeWIP
	}

	// Build ordered chain: optional checked Approvers first, followed by Final Approver last (deduplicated).
	var chainIDs []int64
	for _, id := range dedupeInt64(in.ApproverIDs) {
		if id != in.FinalApproverID {
			chainIDs = append(chainIDs, id)
		}
	}
	chainIDs = append(chainIDs, in.FinalApproverID)

	// Checked Approvers + Final Approver automatically become the authorized copy holders
	in.ApproverIDs = chainIDs
	in.TargetUserIDs = chainIDs

	// Strictly verify official NKB Word template matching the selected Document Type (SOP or WIP)
	if docType == models.DocTypeWIP {
		if _, err := docx.ValidateOfficialWIPTemplate(in.FileBytes); err != nil {
			s.logAudit(&sender.ID, sender.FullName, nil, in.DocNo, "WIP_TEMPLATE_REJECTED", fmt.Sprintf("File %s rejected: %v", in.FileName, err), in.IPAddress)
			return nil, err
		}
	} else {
		if _, err := docx.ValidateOfficialTemplate(in.FileBytes); err != nil {
			s.logAudit(&sender.ID, sender.FullName, nil, in.DocNo, "TEMPLATE_REJECTED", fmt.Sprintf("File %s rejected: %v", in.FileName, err), in.IPAddress)
			return nil, err
		}
	}

	parsed, err := docx.ParseToHTML(in.FileBytes)
	if err != nil {
		return nil, err
	}

	docNo := strings.TrimSpace(in.DocNo)
	if docNo == "" {
		docNo = parsed.DocNoHint
	}
	if docNo == "" {
		prefix := "SOP"
		if docType == models.DocTypeWIP {
			prefix = "WIP"
		}
		docNo = fmt.Sprintf("%s-%s-%03d", prefix, sender.DepartmentCode, time.Now().Unix()%1000)
	}

	relatedSOP := strings.TrimSpace(in.RelatedSOP)
	if relatedSOP == "" && docType == models.DocTypeWIP {
		relatedSOP = parsed.RelatedSOPHint
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = parsed.TitleHint
	}
	if title == "" {
		return nil, errors.New("please enter the SOP Title")
	}

	revNo := strings.TrimSpace(in.RevisionNo)
	if revNo == "" {
		revNo = parsed.RevHint
	}
	if revNo == "" {
		revNo = "00"
	}

	supersedes := strings.TrimSpace(in.Supersedes)
	if supersedes == "" {
		supersedes = parsed.Supersedes
	}
	if supersedes == "" {
		supersedes = "nil"
	}

	now := time.Now()
	issueDate := now.Format("January 2, 2006")
	effDate := "" // Automatically stamped once Final Approver approves the SOP

	reason := strings.TrimSpace(in.ReasonOfChanges)
	if reason == "" {
		reason = "Initial issue"
	}

	// Verify approvers exist and fetch their snapshots
	approvers, err := s.fetchUsersByIDs(in.ApproverIDs)
	if err != nil {
		return nil, err
	}
	if len(approvers) == 0 {
		return nil, ErrNoApprovers
	}

	// Persist original .docx file
	safeName := fmt.Sprintf("sop_%d_%d.docx", sender.ID, time.Now().UnixNano())
	docxPath := filepath.Join(s.uploadDir, safeName)
	if err := os.WriteFile(docxPath, in.FileBytes, 0o644); err != nil {
		return nil, fmt.Errorf("save uploaded docx: %w", err)
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	signLayout := models.NormalizeSignLayout(in.SignLayout)
	var parentID any
	if in.ParentSOPID != nil && *in.ParentSOPID > 0 {
		parentID = *in.ParentSOPID
	}
	res, err := tx.Exec(`
		INSERT INTO sops (
			doc_type, doc_no, related_sop, title, revision_no, supersedes, issue_date, effective_date, reason_of_changes,
			source_file_name, source_file_path, owner_department_id, created_by,
			creator_name_snapshot, creator_position_snapshot, creator_dept_snapshot, creator_sign_snapshot,
			submitted_at, status, sign_layout, parent_sop_id, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, docType, docNo, relatedSOP, title, revNo, supersedes, issueDate, effDate, reason,
		in.FileName, safeName, sender.DepartmentID, sender.ID,
		sender.FullName, sender.Position, sender.DepartmentName, sender.SignaturePath,
		now, models.SOPStatusPending, signLayout, parentID, now, now)
	if err != nil {
		return nil, fmt.Errorf("insert sop: %w", err)
	}
	sopID, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}

	for idx, ap := range approvers {
		roleLabel := "FINAL APPROVED BY"
		if ap.ID != in.FinalApproverID {
			if len(approvers) > 2 {
				roleLabel = fmt.Sprintf("Reviewed / Approved By (%d)", idx+1)
			} else {
				roleLabel = "Reviewed / Approved By"
			}
		}
		_, err := tx.Exec(`
			INSERT INTO sop_approvals (
				sop_id, step_order, role_label, user_id,
				signer_name_snapshot, signer_position_snapshot, signer_dept_snapshot, status
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		`, sopID, idx+1, roleLabel, ap.ID, ap.FullName, ap.Position, ap.DepartmentName, models.ApprovalPending)
		if err != nil {
			return nil, fmt.Errorf("insert approval: %w", err)
		}
	}

	for _, userID := range in.TargetUserIDs {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO sop_user_recipients (sop_id, user_id) VALUES (?, ?)`, sopID, userID); err != nil {
			return nil, fmt.Errorf("insert target user: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	// Render PDF with Sender's E-Sign + Pending Approver slots
	if err := s.RegeneratePDF(sopID, parsed.BodyHTML); err != nil {
		return nil, fmt.Errorf("generate initial SOP PDF: %w", err)
	}

	// Notify first approver in chain
	firstApprover := approvers[0]
	s.createNotification(firstApprover.ID, &sopID, "New SOP For Your Approval",
		fmt.Sprintf("%s (%s) submitted %s — %s for your review and E-Signature.", sender.FullName, sender.Position, docNo, title), "warning")

	s.logAudit(&sender.ID, sender.FullName, &sopID, docNo, "SOP_SUBMITTED",
		fmt.Sprintf("Submitted SOP %s (%s) to %d checked Approver(s) / Copy Holder(s)", docNo, title, len(approvers)), in.IPAddress)

	return s.GetSOPByID(sopID)
}

func (s *Service) ResubmitSOP(sender *models.User, sopID int64, in SubmitInput) (*models.SOP, error) {
	if !sender.HasSignature() {
		return nil, ErrNoSignature
	}
	sop, err := s.GetSOPByID(sopID)
	if err != nil {
		return nil, err
	}
	if sop.CreatedBy != sender.ID && !sender.IsAdmin() {
		return nil, ErrNotAllowed
	}
	if sop.Status != models.SOPStatusReturned {
		return nil, ErrNotReturned
	}

	if sop.IsWIP() {
		if _, err := docx.ValidateOfficialWIPTemplate(in.FileBytes); err != nil {
			s.logAudit(&sender.ID, sender.FullName, &sopID, sop.DocNo, "WIP_TEMPLATE_REJECTED", fmt.Sprintf("Resubmit file %s rejected: %v", in.FileName, err), in.IPAddress)
			return nil, err
		}
	} else {
		if _, err := docx.ValidateOfficialTemplate(in.FileBytes); err != nil {
			s.logAudit(&sender.ID, sender.FullName, &sopID, sop.DocNo, "TEMPLATE_REJECTED", fmt.Sprintf("Resubmit file %s rejected: %v", in.FileName, err), in.IPAddress)
			return nil, err
		}
	}

	parsed, err := docx.ParseToHTML(in.FileBytes)
	if err != nil {
		return nil, err
	}

	safeName := fmt.Sprintf("sop_%d_%d_rev.docx", sender.ID, time.Now().UnixNano())
	docxPath := filepath.Join(s.uploadDir, safeName)
	if err := os.WriteFile(docxPath, in.FileBytes, 0o644); err != nil {
		return nil, fmt.Errorf("save revised docx: %w", err)
	}

	docNo := strings.TrimSpace(in.DocNo)
	if docNo == "" {
		docNo = sop.DocNo
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = sop.Title
	}
	revNo := strings.TrimSpace(in.RevisionNo)
	if revNo == "" {
		revNo = sop.RevisionNo
	}
	supersedes := strings.TrimSpace(in.Supersedes)
	if supersedes == "" {
		supersedes = sop.Supersedes
	}
	reason := strings.TrimSpace(in.ReasonOfChanges)
	if reason == "" {
		reason = sop.ReasonOfChanges
	}

	now := time.Now()
	issueDate := now.Format("January 2, 2006")
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	_, err = tx.Exec(`
		UPDATE sops SET
			doc_no = ?, title = ?, revision_no = ?, supersedes = ?, issue_date = ?, effective_date = '', reason_of_changes = ?,
			source_file_name = ?, source_file_path = ?,
			creator_name_snapshot = ?, creator_position_snapshot = ?, creator_dept_snapshot = ?, creator_sign_snapshot = ?,
			submitted_at = ?, status = ?, return_remarks = '', returned_by_name = '', updated_at = ?
		WHERE id = ?
	`, docNo, title, revNo, supersedes, issueDate, reason,
		in.FileName, safeName,
		sender.FullName, sender.Position, sender.DepartmentName, sender.SignaturePath,
		now, models.SOPStatusPending, now, sopID)
	if err != nil {
		return nil, err
	}

	// Reset approval steps back to PENDING (or update if new approvers were checked)
	in.ApproverIDs = dedupeInt64(in.ApproverIDs)
	if len(in.ApproverIDs) > 0 {
		approvers, err := s.fetchUsersByIDs(in.ApproverIDs)
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`DELETE FROM sop_approvals WHERE sop_id = ?`, sopID); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`DELETE FROM sop_user_recipients WHERE sop_id = ?`, sopID); err != nil {
			return nil, err
		}
		for idx, ap := range approvers {
			roleLabel := "Approved By (Dept. Head)"
			if len(approvers) > 1 && idx < len(approvers)-1 {
				roleLabel = fmt.Sprintf("Reviewed / Approved By (%d)", idx+1)
			} else if len(approvers) > 1 {
				roleLabel = "Final Approved By"
			}
			if _, err := tx.Exec(`
				INSERT INTO sop_approvals (
					sop_id, step_order, role_label, user_id,
					signer_name_snapshot, signer_position_snapshot, signer_dept_snapshot, status
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			`, sopID, idx+1, roleLabel, ap.ID, ap.FullName, ap.Position, ap.DepartmentName, models.ApprovalPending); err != nil {
				return nil, err
			}
			if _, err := tx.Exec(`INSERT OR IGNORE INTO sop_user_recipients (sop_id, user_id) VALUES (?, ?)`, sopID, ap.ID); err != nil {
				return nil, err
			}
		}
	} else {
		if _, err := tx.Exec(`
			UPDATE sop_approvals
			SET status = ?, signature_path_snapshot = '', remarks = '', acted_at = NULL
			WHERE sop_id = ?
		`, models.ApprovalPending, sopID); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	if err := s.RegeneratePDF(sopID, parsed.BodyHTML); err != nil {
		return nil, fmt.Errorf("regenerate revised PDF: %w", err)
	}

	updated, err := s.GetSOPByID(sopID)
	if err != nil {
		return nil, err
	}
	if len(updated.Approvals) > 0 {
		s.createNotification(updated.Approvals[0].UserID, &sopID, "Revised SOP Re-Submitted",
			fmt.Sprintf("%s re-submitted revised SOP %s — %s for your approval.", sender.FullName, updated.DocNo, updated.Title), "warning")
	}

	s.logAudit(&sender.ID, sender.FullName, &sopID, updated.DocNo, "SOP_RESUBMITTED",
		fmt.Sprintf("Re-submitted revised Word file %s", in.FileName), in.IPAddress)
	return updated, nil
}

func (s *Service) ApproveSOP(approver *models.User, sopID int64, remarks, pin, ip string) (*models.SOP, error) {
	if !approver.HasSignature() {
		return nil, ErrNoSignature
	}
	if approver.HasSigningPIN() && !auth.CheckPassword(approver.SigningPINHash, pin) {
		return nil, ErrInvalidPIN
	}

	sop, err := s.GetSOPByID(sopID)
	if err != nil {
		return nil, err
	}
	if sop.Status != models.SOPStatusPending {
		return nil, ErrNotCurrentApprover
	}

	activeStep := s.ActiveApprovalStep(sop)
	if activeStep == nil || activeStep.UserID != approver.ID {
		return nil, ErrNotCurrentApprover
	}

	now := time.Now()
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	_, err = tx.Exec(`
		UPDATE sop_approvals
		SET status = ?,
		    signer_name_snapshot = ?,
		    signer_position_snapshot = ?,
		    signer_dept_snapshot = ?,
		    signature_path_snapshot = ?,
		    remarks = ?,
		    acted_at = ?
		WHERE id = ?
	`, models.ApprovalApproved, approver.FullName, approver.Position, approver.DepartmentName,
		approver.SignaturePath, strings.TrimSpace(remarks), now, activeStep.ID)
	if err != nil {
		return nil, err
	}

	// Check remaining pending approvals
	var remaining int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sop_approvals WHERE sop_id = ? AND status = ?`, sopID, models.ApprovalPending).Scan(&remaining); err != nil {
		return nil, err
	}

	fullyApproved := remaining == 0
	var nextApproverID int64

	if fullyApproved {
		effectiveDate := now.Format("January 2, 2006")
		// Archive any previous approved document of the same DocType+DocNo (or explicit ParentSOPID) into Previous SOP / Previous WIP
		_, _ = tx.Exec(`
			UPDATE sops
			SET status = ?, is_previous = 1, updated_at = ?
			WHERE COALESCE(NULLIF(doc_type, ''), 'SOP') = ? AND doc_no = ? AND id != ? AND status = ?
		`, models.SOPStatusSuperseded, now, sop.DocType, sop.DocNo, sopID, models.SOPStatusApproved)
		if sop.ParentSOPID != nil && *sop.ParentSOPID > 0 && *sop.ParentSOPID != sopID {
			_, _ = tx.Exec(`
				UPDATE sops
				SET status = ?, is_previous = 1, updated_at = ?
				WHERE id = ? AND status = ?
			`, models.SOPStatusSuperseded, now, *sop.ParentSOPID, models.SOPStatusApproved)
		}

		_, err = tx.Exec(`
			UPDATE sops
			SET status = ?, effective_date = ?, approved_at = ?, updated_at = ?
			WHERE id = ?
		`, models.SOPStatusApproved, effectiveDate, now, now, sopID)
		if err != nil {
			return nil, err
		}

		_, err = tx.Exec(`UPDATE sop_departments SET distributed_at = ? WHERE sop_id = ?`, now, sopID)
		if err != nil {
			return nil, err
		}
		_, err = tx.Exec(`UPDATE sop_user_recipients SET distributed_at = ? WHERE sop_id = ?`, now, sopID)
		if err != nil {
			return nil, err
		}
	} else {
		_ = tx.QueryRow(`
			SELECT user_id FROM sop_approvals
			WHERE sop_id = ? AND status = ?
			ORDER BY step_order ASC LIMIT 1
		`, sopID, models.ApprovalPending).Scan(&nextApproverID)

		_, _ = tx.Exec(`UPDATE sops SET updated_at = ? WHERE id = ?`, now, sopID)
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	// Re-render NKB SOP PDF with the new E-Signature stamped!
	if err := s.RegeneratePDF(sopID, ""); err != nil {
		return nil, fmt.Errorf("stamp approver signature on PDF: %w", err)
	}

	if fullyApproved {
		// Notify sender that their SOP is Approved!
		s.createNotification(sop.CreatedBy, &sopID, "SOP Approved & Distributed",
			fmt.Sprintf("Your SOP %s — %s has been fully approved and distributed to the selected users.", sop.DocNo, sop.Title), "success")

		// Notify ONLY checked Target Users!
		s.notifyDistributedRecipients(sopID, sop.DocNo, sop.Title, sop.CreatedBy)

		s.logAudit(&approver.ID, approver.FullName, &sopID, sop.DocNo, "SOP_FULLY_APPROVED",
			fmt.Sprintf("Final approval signed by %s (%s). Distributed to selected users.", approver.FullName, approver.Position), ip)
	} else {
		if nextApproverID > 0 {
			s.createNotification(nextApproverID, &sopID, "SOP Ready For Your Approval",
				fmt.Sprintf("%s (%s) signed SOP %s — %s. It is now your turn to review and sign.", approver.FullName, approver.Position, sop.DocNo, sop.Title), "warning")
		}
		s.createNotification(sop.CreatedBy, &sopID, "SOP Step Approved",
			fmt.Sprintf("%s (%s) approved your SOP %s. Forwarded to next approver.", approver.FullName, approver.Position, sop.DocNo), "info")

		s.logAudit(&approver.ID, approver.FullName, &sopID, sop.DocNo, "SOP_STEP_APPROVED",
			fmt.Sprintf("Signed by %s (%s). %d approver(s) remaining.", approver.FullName, approver.Position, remaining), ip)
	}

	return s.GetSOPByID(sopID)
}

func (s *Service) ReturnSOP(approver *models.User, sopID int64, remarks, ip string) (*models.SOP, error) {
	remarks = strings.TrimSpace(remarks)
	if remarks == "" {
		return nil, ErrRemarksRequired
	}

	sop, err := s.GetSOPByID(sopID)
	if err != nil {
		return nil, err
	}
	if sop.Status != models.SOPStatusPending {
		return nil, ErrNotCurrentApprover
	}

	activeStep := s.ActiveApprovalStep(sop)
	if activeStep == nil || activeStep.UserID != approver.ID {
		return nil, ErrNotCurrentApprover
	}

	now := time.Now()
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	_, err = tx.Exec(`
		UPDATE sop_approvals
		SET status = ?, remarks = ?, acted_at = ?
		WHERE id = ?
	`, models.ApprovalReturned, remarks, now, activeStep.ID)
	if err != nil {
		return nil, err
	}

	_, err = tx.Exec(`
		UPDATE sops
		SET status = ?, return_remarks = ?, returned_by_name = ?, updated_at = ?
		WHERE id = ?
	`, models.SOPStatusReturned, remarks, fmt.Sprintf("%s (%s)", approver.FullName, approver.Position), now, sopID)
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	_ = s.RegeneratePDF(sopID, "")

	// Notify Sender that the SOP was returned for revision!
	s.createNotification(sop.CreatedBy, &sopID, "SOP Returned for Revision",
		fmt.Sprintf("%s (%s) did not approve %s — %s. Remarks: %s", approver.FullName, approver.Position, sop.DocNo, sop.Title, remarks), "danger")

	s.logAudit(&approver.ID, approver.FullName, &sopID, sop.DocNo, "SOP_RETURNED",
		fmt.Sprintf("Returned to sender by %s (%s). Remarks: %s", approver.FullName, approver.Position, remarks), ip)

	return s.GetSOPByID(sopID)
}

func (s *Service) AcknowledgeSOP(user *models.User, sopID int64, ip string) error {
	allowed, err := s.CanUserAccessSOP(user, sopID)
	if err != nil || !allowed {
		return ErrNotAllowed
	}
	sop, err := s.GetSOPByID(sopID)
	if err != nil {
		return err
	}
	if sop.Status != models.SOPStatusApproved {
		return errors.New("only approved SOPs can be acknowledged")
	}

	_, err = s.db.Exec(`INSERT OR IGNORE INTO sop_acknowledgments (sop_id, user_id, acknowledged_at) VALUES (?, ?, ?)`,
		sopID, user.ID, time.Now())
	if err != nil {
		return err
	}
	s.logAudit(&user.ID, user.FullName, &sopID, sop.DocNo, "SOP_ACKNOWLEDGED",
		fmt.Sprintf("%s (%s - %s) read and acknowledged SOP %s", user.FullName, user.Position, user.DepartmentName, sop.DocNo), ip)
	return nil
}

// RegeneratePDF re-parses the stored official Word file and renders a fresh NKB PDF
// with all current signatures (Prepared By + all Approvers).
func (s *Service) RegeneratePDF(sopID int64, preParsedBodyHTML string) error {
	sop, err := s.GetSOPByID(sopID)
	if err != nil {
		return err
	}

	bodyHTML := preParsedBodyHTML
	if bodyHTML == "" {
		rawDocx, err := os.ReadFile(filepath.Join(s.uploadDir, filepath.Base(sop.SourceFilePath)))
		if err != nil {
			return fmt.Errorf("read stored docx: %w", err)
		}
		parsed, err := docx.ParseToHTML(rawDocx)
		if err != nil {
			return fmt.Errorf("parse stored docx: %w", err)
		}
		bodyHTML = parsed.BodyHTML
	}

	sigs := []pdfengine.Signatory{
		{
			RoleLabel:     "Prepared By",
			FullName:      sop.CreatorName,
			Position:      sop.CreatorPosition,
			Department:    sop.CreatorDeptName,
			SignaturePath: sop.CreatorSignPath,
			Status:        "SIGNED",
			SignedAt:      sop.SubmittedAt.Format("Jan 02, 2006 03:04 PM"),
		},
	}

	for _, ap := range sop.Approvals {
		actedStr := ""
		if ap.ActedAt != nil {
			actedStr = ap.ActedAt.Format("Jan 02, 2006 03:04 PM")
		}
		sigs = append(sigs, pdfengine.Signatory{
			RoleLabel:     ap.RoleLabel,
			FullName:      ap.SignerName,
			Position:      ap.SignerPosition,
			Department:    ap.SignerDepartment,
			SignaturePath: ap.SignaturePathSnapshot,
			Status:        ap.Status,
			SignedAt:      actedStr,
			Remarks:       ap.Remarks,
		})
	}

	pdfBytes, shaHex, err := s.renderer.RenderPDF(pdfengine.RenderInput{
		DocType:       sop.DocType,
		DocNo:         sop.DocNo,
		RelatedSOP:    sop.RelatedSOP,
		Title:         sop.Title,
		RevisionNo:    sop.RevisionNo,
		Supersedes:    sop.Supersedes,
		IssueDate:     sop.IssueDate,
		EffectiveDate: sop.EffectiveDate,
		Status:        sop.Status,
		SignLayout:    sop.SignLayoutOrDefault(),
		BodyHTML:      bodyHTML,
		Signatories:   sigs,
	})
	if err != nil {
		return err
	}

	pdfName := fmt.Sprintf("sop_%d_v%d.pdf", sop.ID, time.Now().UnixNano())
	fullPDFPath := filepath.Join(s.pdfDir, pdfName)
	if err := os.WriteFile(fullPDFPath, pdfBytes, 0o644); err != nil {
		return fmt.Errorf("write generated pdf: %w", err)
	}

	oldPDF := sop.CurrentPDFPath
	_, err = s.db.Exec(`UPDATE sops SET current_pdf_path = ?, pdf_sha256 = ?, updated_at = ? WHERE id = ?`,
		pdfName, shaHex, time.Now(), sop.ID)
	if err != nil {
		return err
	}

	if oldPDF != "" && oldPDF != pdfName {
		_ = os.Remove(filepath.Join(s.pdfDir, filepath.Base(oldPDF)))
	}
	return nil
}

// UpdateSignLayout changes the PDF Signatory Block layout design for a document and re-renders its PDF.
func (s *Service) UpdateSignLayout(actor *models.User, sopID int64, layout, ip string) error {
	sop, err := s.GetSOPByID(sopID)
	if err != nil {
		return err
	}
	if sop.IsPrevious {
		return errors.New("previous uploaded files do not use a generated signatory block")
	}
	if !actor.IsAdmin() && sop.CreatedBy != actor.ID {
		return ErrNotAllowed
	}
	norm := models.NormalizeSignLayout(layout)
	if _, err := s.db.Exec(`UPDATE sops SET sign_layout = ?, updated_at = ? WHERE id = ?`, norm, time.Now(), sopID); err != nil {
		return err
	}
	if err := s.RegeneratePDF(sopID, ""); err != nil {
		return err
	}
	s.logAudit(&actor.ID, actor.FullName, &sopID, sop.DocNo, "SOP_SIGN_LAYOUT_UPDATED",
		fmt.Sprintf("Changed Signatory Layout to %s", norm), ip)
	return nil
}

// CanUserAccessSOP enforces strict copy isolation:
// - Admin: allowed
// - Sender (created_by): allowed
// - Assigned Approver: allowed
// - Target Department member OR Target User recipient: allowed ONLY if SOP is APPROVED or SUPERSEDED
// - Everyone else: STRICTLY DENIED (no copy in system)
func (s *Service) CanUserAccessSOP(user *models.User, sopID int64) (bool, error) {
	if user == nil {
		return false, nil
	}
	if user.IsAdmin() {
		return true, nil
	}

	var createdBy int64
	var status string
	err := s.db.QueryRow(`SELECT created_by, status FROM sops WHERE id = ?`, sopID).Scan(&createdBy, &status)
	if err != nil {
		return false, err
	}
	if createdBy == user.ID {
		return true, nil
	}

	// Check if user is one of the assigned approvers
	var apCount int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM sop_approvals WHERE sop_id = ? AND user_id = ?`, sopID, user.ID).Scan(&apCount); err == nil && apCount > 0 {
		return true, nil
	}

	// Target recipients ONLY have access once the SOP is APPROVED (or archived SUPERSEDED)
	// Strictly checked per individual User (no department-wide leak).
	if status == models.SOPStatusApproved || status == models.SOPStatusSuperseded {
		var userMatch int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM sop_user_recipients WHERE sop_id = ? AND user_id = ?`, sopID, user.ID).Scan(&userMatch); err == nil && userMatch > 0 {
			return true, nil
		}
	}

	return false, nil
}

func (s *Service) ActiveApprovalStep(sop *models.SOP) *models.SOPApproval {
	if sop == nil || sop.Status != models.SOPStatusPending {
		return nil
	}
	for i := range sop.Approvals {
		if sop.Approvals[i].Status == models.ApprovalPending {
			return &sop.Approvals[i]
		}
	}
	return nil
}

type SubmitPreviousInput struct {
	DocType         string // "SOP" or "WIP"
	DocNo           string
	RelatedSOP      string
	Title           string
	RevisionNo      string
	Supersedes      string
	IssueDate       string
	EffectiveDate   string
	ReasonOfChanges string
	SignLayout      string
	FileName        string
	FileBytes       []byte
	TargetUserIDs   []int64
	IPAddress       string
}

// SubmitPreviousSOP uploads an already-approved legacy/previous SOP or WIP (.pdf or .docx)
// directly as APPROVED (no approval chain needed) and distributes copies exclusively
// to the selected target recipient users.
func (s *Service) SubmitPreviousSOP(sender *models.User, in SubmitPreviousInput) (*models.SOP, error) {
	in.TargetUserIDs = dedupeInt64(in.TargetUserIDs)
	if len(in.TargetUserIDs) == 0 {
		return nil, ErrNoTargets
	}

	docType := models.DocTypeSOP
	if strings.EqualFold(strings.TrimSpace(in.DocType), models.DocTypeWIP) {
		docType = models.DocTypeWIP
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		return nil, errors.New("please enter the Document Title")
	}
	docNo := strings.TrimSpace(in.DocNo)
	if docNo == "" {
		docNo = fmt.Sprintf("%s-PREV-%03d", docType, time.Now().Unix()%1000)
	}
	relatedSOP := strings.TrimSpace(in.RelatedSOP)
	revNo := strings.TrimSpace(in.RevisionNo)
	if revNo == "" {
		revNo = "00"
	}
	supersedes := strings.TrimSpace(in.Supersedes)
	if supersedes == "" {
		supersedes = "nil"
	}
	now := time.Now()
	issueDate := strings.TrimSpace(in.IssueDate)
	if issueDate == "" {
		issueDate = now.Format("January 2, 2006")
	}
	effDate := strings.TrimSpace(in.EffectiveDate)
	if effDate == "" {
		effDate = issueDate
	}
	reason := strings.TrimSpace(in.ReasonOfChanges)
	if reason == "" {
		reason = "Previous Approved SOP (Direct Distribution)"
	}

	ext := strings.ToLower(filepath.Ext(in.FileName))
	if ext != ".pdf" && ext != ".docx" {
		return nil, errors.New("please upload a PDF (.pdf) or Microsoft Word (.docx) file for a Previous SOP")
	}

	var pdfBytes []byte
	var shaHex string
	var safeSrcName string

	if ext == ".pdf" {
		if len(in.FileBytes) < 4 || string(in.FileBytes[:4]) != "%PDF" {
			return nil, errors.New("the uploaded file is not a valid PDF document")
		}
		pdfBytes = in.FileBytes
		sum := sha256.Sum256(pdfBytes)
		shaHex = hex.EncodeToString(sum[:])
		safeSrcName = fmt.Sprintf("prev_%d_%d.pdf", sender.ID, time.Now().UnixNano())
		if err := os.WriteFile(filepath.Join(s.uploadDir, safeSrcName), in.FileBytes, 0o644); err != nil {
			return nil, fmt.Errorf("save uploaded pdf: %w", err)
		}
	} else {
		parsed, err := docx.ParseToHTML(in.FileBytes)
		if err != nil {
			return nil, err
		}
		safeSrcName = fmt.Sprintf("prev_%d_%d.docx", sender.ID, time.Now().UnixNano())
		if err := os.WriteFile(filepath.Join(s.uploadDir, safeSrcName), in.FileBytes, 0o644); err != nil {
			return nil, fmt.Errorf("save uploaded docx: %w", err)
		}
		var err2 error
		pdfBytes, shaHex, err2 = s.renderer.RenderPDF(pdfengine.RenderInput{
			DocType:       docType,
			DocNo:         docNo,
			RelatedSOP:    relatedSOP,
			Title:         title,
			RevisionNo:    revNo,
			Supersedes:    supersedes,
			IssueDate:     issueDate,
			EffectiveDate: effDate,
			Status:        models.SOPStatusApproved,
			BodyHTML:      parsed.BodyHTML,
			Signatories:   nil,
		})
		if err2 != nil {
			return nil, fmt.Errorf("convert previous docx to PDF: %w", err2)
		}
	}

	pdfName := fmt.Sprintf("sop_prev_%d_%d.pdf", sender.ID, time.Now().UnixNano())
	if err := os.WriteFile(filepath.Join(s.pdfDir, pdfName), pdfBytes, 0o644); err != nil {
		return nil, fmt.Errorf("save pdf file: %w", err)
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	res, err := tx.Exec(`
		INSERT INTO sops (
			doc_type, doc_no, related_sop, title, revision_no, supersedes, issue_date, effective_date, reason_of_changes,
			source_file_name, source_file_path, current_pdf_path, pdf_sha256,
			owner_department_id, created_by,
			creator_name_snapshot, creator_position_snapshot, creator_dept_snapshot, creator_sign_snapshot,
			submitted_at, status, is_previous, approved_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?)
	`, docType, docNo, relatedSOP, title, revNo, supersedes, issueDate, effDate, reason,
		in.FileName, safeSrcName, pdfName, shaHex,
		sender.DepartmentID, sender.ID,
		sender.FullName, sender.Position, sender.DepartmentName, sender.SignaturePath,
		now, models.SOPStatusApproved, now, now, now)
	if err != nil {
		return nil, fmt.Errorf("insert previous sop: %w", err)
	}
	sopID, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}

	for _, uid := range in.TargetUserIDs {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO sop_user_recipients (sop_id, user_id, distributed_at) VALUES (?, ?, ?)`, sopID, uid, now); err != nil {
			return nil, fmt.Errorf("insert recipient: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	s.notifyDistributedRecipients(sopID, docNo, title, sender.ID)
	s.logAudit(&sender.ID, sender.FullName, &sopID, docNo, "PREVIOUS_SOP_UPLOADED",
		fmt.Sprintf("Uploaded Previous Approved SOP %s (%s) directly to %d recipient user(s)", docNo, title, len(in.TargetUserIDs)), in.IPAddress)

	return s.GetSOPByID(sopID)
}

// AddRecipientsToPreviousSOP allows the uploader or Admin to send an already-uploaded Previous SOP
// to additional users later.
func (s *Service) AddRecipientsToPreviousSOP(actor *models.User, sopID int64, userIDs []int64, ip string) error {
	sop, err := s.GetSOPByID(sopID)
	if err != nil {
		return err
	}
	if !sop.IsPrevious {
		return errors.New("recipients can only be added directly on Previous SOP files")
	}
	if sop.CreatedBy != actor.ID && !actor.IsAdmin() {
		return ErrNotAllowed
	}
	userIDs = dedupeInt64(userIDs)
	if len(userIDs) == 0 {
		return ErrNoTargets
	}

	now := time.Now()
	for _, uid := range userIDs {
		res, err := s.db.Exec(`INSERT OR IGNORE INTO sop_user_recipients (sop_id, user_id, distributed_at) VALUES (?, ?, ?)`, sopID, uid, now)
		if err == nil {
			if aff, _ := res.RowsAffected(); aff > 0 && uid != actor.ID {
				s.createNotification(uid, &sopID, "Previous Approved SOP Copy Received",
					fmt.Sprintf("Previous SOP %s — %s has been shared with you by %s.", sop.DocNo, sop.Title, actor.FullName), "info")
			}
		}
	}
	s.logAudit(&actor.ID, actor.FullName, &sopID, sop.DocNo, "PREVIOUS_SOP_SHARED",
		fmt.Sprintf("Shared Previous SOP %s to %d user(s)", sop.DocNo, len(userIDs)), ip)
	return nil
}

func (s *Service) GetSOPByID(id int64) (*models.SOP, error) {
	var sop models.SOP
	var approvedAt sql.NullTime
	var parentID sql.NullInt64
	var isPrev int
	err := s.db.QueryRow(`
		SELECT s.id, COALESCE(NULLIF(s.doc_type, ''), 'SOP'), s.doc_no, COALESCE(s.related_sop, ''), s.title, s.revision_no, s.supersedes, s.issue_date, s.effective_date,
		       s.reason_of_changes, s.source_file_name, s.source_file_path, s.current_pdf_path, s.pdf_sha256,
		       s.owner_department_id, d.name, s.created_by,
		       s.creator_name_snapshot, s.creator_position_snapshot, s.creator_dept_snapshot, s.creator_sign_snapshot,
		       s.submitted_at, s.status, s.is_previous, s.parent_sop_id, COALESCE(NULLIF(s.sign_layout, ''), 'classic-grid'), s.return_remarks, s.returned_by_name, s.approved_at, s.created_at, s.updated_at
		FROM sops s
		JOIN departments d ON d.id = s.owner_department_id
		WHERE s.id = ?
	`, id).Scan(
		&sop.ID, &sop.DocType, &sop.DocNo, &sop.RelatedSOP, &sop.Title, &sop.RevisionNo, &sop.Supersedes, &sop.IssueDate, &sop.EffectiveDate,
		&sop.ReasonOfChanges, &sop.SourceFileName, &sop.SourceFilePath, &sop.CurrentPDFPath, &sop.PDFSHA256,
		&sop.OwnerDepartmentID, &sop.OwnerDepartmentName, &sop.CreatedBy,
		&sop.CreatorName, &sop.CreatorPosition, &sop.CreatorDeptName, &sop.CreatorSignPath,
		&sop.SubmittedAt, &sop.Status, &isPrev, &parentID, &sop.SignLayout, &sop.ReturnRemarks, &sop.ReturnedByName, &approvedAt, &sop.CreatedAt, &sop.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	sop.IsPrevious = isPrev == 1
	if parentID.Valid && parentID.Int64 > 0 {
		pid := parentID.Int64
		sop.ParentSOPID = &pid
	}
	sop.CreatorName = models.FormatProperName(sop.CreatorName)
	sop.CreatorPosition = models.FormatProperPosition(sop.CreatorPosition)
	if approvedAt.Valid {
		t := approvedAt.Time
		sop.ApprovedAt = &t
	}

	// Load approvals
	rows, err := s.db.Query(`
		SELECT id, sop_id, step_order, role_label, user_id,
		       signer_name_snapshot, signer_position_snapshot, signer_dept_snapshot,
		       signature_path_snapshot, status, remarks, acted_at
		FROM sop_approvals
		WHERE sop_id = ?
		ORDER BY step_order ASC
	`, id)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var ap models.SOPApproval
			var acted sql.NullTime
			if err := rows.Scan(
				&ap.ID, &ap.SOPID, &ap.StepOrder, &ap.RoleLabel, &ap.UserID,
				&ap.SignerName, &ap.SignerPosition, &ap.SignerDepartment,
				&ap.SignaturePathSnapshot, &ap.Status, &ap.Remarks, &acted,
			); err == nil {
				ap.SignerName = models.FormatProperName(ap.SignerName)
				ap.SignerPosition = models.FormatProperPosition(ap.SignerPosition)
				if acted.Valid {
					t := acted.Time
					ap.ActedAt = &t
				}
				if ap.Status == models.ApprovalApproved {
					sop.SignedCount++
				}
				sop.Approvals = append(sop.Approvals, ap)
			}
		}
	}
	sop.TotalApprovers = len(sop.Approvals)

	// Load target departments
	drows, err := s.db.Query(`
		SELECT d.id, d.code, d.name, d.description
		FROM sop_departments sd
		JOIN departments d ON d.id = sd.department_id
		WHERE sd.sop_id = ?
		ORDER BY d.name ASC
	`, id)
	if err == nil {
		defer drows.Close()
		for drows.Next() {
			var d models.Department
			if err := drows.Scan(&d.ID, &d.Code, &d.Name, &d.Description); err == nil {
				sop.TargetDepts = append(sop.TargetDepts, d)
			}
		}
	}

	// Load target specific users
	urows, err := s.db.Query(`
		SELECT u.id, u.full_name, u.position, d.name
		FROM sop_user_recipients sr
		JOIN users u ON u.id = sr.user_id
		JOIN departments d ON d.id = u.department_id
		WHERE sr.sop_id = ?
		ORDER BY u.full_name ASC
	`, id)
	if err == nil {
		defer urows.Close()
		for urows.Next() {
			var u models.User
			if err := urows.Scan(&u.ID, &u.FullName, &u.Position, &u.DepartmentName); err == nil {
				u.FullName = models.FormatProperName(u.FullName)
				u.Position = models.FormatProperPosition(u.Position)
				sop.TargetUsers = append(sop.TargetUsers, u)
			}
		}
	}

	// Load acknowledgments
	arows, err := s.db.Query(`
		SELECT a.id, a.sop_id, a.user_id, u.full_name, u.position, d.name, a.acknowledged_at
		FROM sop_acknowledgments a
		JOIN users u ON u.id = a.user_id
		JOIN departments d ON d.id = u.department_id
		WHERE a.sop_id = ?
		ORDER BY a.acknowledged_at DESC
	`, id)
	if err == nil {
		defer arows.Close()
		for arows.Next() {
			var ack models.SOPAcknowledgment
			if err := arows.Scan(&ack.ID, &ack.SOPID, &ack.UserID, &ack.UserName, &ack.UserPosition, &ack.DepartmentName, &ack.AcknowledgedAt); err == nil {
				sop.Acknowledgments = append(sop.Acknowledgments, ack)
			}
		}
	}

	return &sop, nil
}

// ListSOPsForUser returns strictly scoped SOPs by view tab:
// - "my_dept": Approved SOPs distributed ONLY to the user's department or explicitly to the user
// - "my_approved": Approved SOPs submitted by this user OR approved by this user
// - "my_pending": Pending SOPs submitted by this user
// - "my_returned": Returned SOPs sent back to this user for revision
// - "to_approve": Pending SOPs currently waiting on THIS user's signature (active turn!)
// - "all_admin": Admin-only complete view
func (s *Service) ListSOPsForUser(user *models.User, tab, search string) ([]models.SOP, error) {
	search = strings.TrimSpace(search)
	like := "%" + strings.ToLower(search) + "%"

	var query string
	var args []any

	baseSelect := `
		SELECT DISTINCT s.id
		FROM sops s
	`

	switch tab {
	case "sop":
		if user.IsAdmin() {
			query = baseSelect + ` WHERE COALESCE(NULLIF(s.doc_type, ''), 'SOP') = 'SOP' AND s.is_previous = 0 AND s.status != 'SUPERSEDED'`
		} else {
			query = baseSelect + `
				LEFT JOIN sop_user_recipients sr ON sr.sop_id = s.id AND sr.user_id = ?
				WHERE COALESCE(NULLIF(s.doc_type, ''), 'SOP') = 'SOP'
				  AND s.is_previous = 0
				  AND s.status = 'APPROVED'
				  AND (sr.user_id IS NOT NULL OR s.created_by = ?)
			`
			args = append(args, user.ID, user.ID)
		}
	case "wip":
		if user.IsAdmin() {
			query = baseSelect + ` WHERE s.doc_type = 'WIP' AND s.is_previous = 0 AND s.status != 'SUPERSEDED'`
		} else {
			query = baseSelect + `
				LEFT JOIN sop_user_recipients sr ON sr.sop_id = s.id AND sr.user_id = ?
				WHERE s.doc_type = 'WIP'
				  AND s.is_previous = 0
				  AND s.status = 'APPROVED'
				  AND (sr.user_id IS NOT NULL OR s.created_by = ?)
			`
			args = append(args, user.ID, user.ID)
		}
	case "previous_sop":
		if user.IsAdmin() {
			query = baseSelect + ` WHERE COALESCE(NULLIF(s.doc_type, ''), 'SOP') = 'SOP' AND (s.is_previous = 1 OR s.status = 'SUPERSEDED')`
		} else {
			query = baseSelect + `
				LEFT JOIN sop_user_recipients sr ON sr.sop_id = s.id AND sr.user_id = ?
				WHERE COALESCE(NULLIF(s.doc_type, ''), 'SOP') = 'SOP'
				  AND (s.is_previous = 1 OR s.status = 'SUPERSEDED')
				  AND s.status IN ('APPROVED', 'SUPERSEDED')
				  AND (sr.user_id IS NOT NULL OR s.created_by = ?)
			`
			args = append(args, user.ID, user.ID)
		}
	case "previous_wip":
		if user.IsAdmin() {
			query = baseSelect + ` WHERE s.doc_type = 'WIP' AND (s.is_previous = 1 OR s.status = 'SUPERSEDED')`
		} else {
			query = baseSelect + `
				LEFT JOIN sop_user_recipients sr ON sr.sop_id = s.id AND sr.user_id = ?
				WHERE s.doc_type = 'WIP'
				  AND (s.is_previous = 1 OR s.status = 'SUPERSEDED')
				  AND s.status IN ('APPROVED', 'SUPERSEDED')
				  AND (sr.user_id IS NOT NULL OR s.created_by = ?)
			`
			args = append(args, user.ID, user.ID)
		}
	case "to_approve":
		query = baseSelect + `
			JOIN sop_approvals a ON a.sop_id = s.id
			WHERE s.status = 'PENDING_APPROVAL'
			  AND a.user_id = ?
			  AND a.status = 'PENDING'
			  AND a.step_order = (
			      SELECT MIN(a2.step_order) FROM sop_approvals a2
			      WHERE a2.sop_id = s.id AND a2.status = 'PENDING'
			  )
		`
		args = append(args, user.ID)
	case "my_returned":
		query = baseSelect + ` WHERE s.created_by = ? AND s.status = 'RETURNED'`
		args = append(args, user.ID)
	case "my_pending":
		query = baseSelect + ` WHERE s.created_by = ? AND s.status = 'PENDING_APPROVAL'`
		args = append(args, user.ID)
	case "my_approved":
		query = baseSelect + `
			LEFT JOIN sop_approvals a ON a.sop_id = s.id AND a.user_id = ? AND a.status = 'APPROVED'
			WHERE s.status = 'APPROVED' AND (s.created_by = ? OR a.id IS NOT NULL)
		`
		args = append(args, user.ID, user.ID)
	case "all_admin":
		if !user.IsAdmin() {
			return nil, ErrNotAllowed
		}
		query = baseSelect + ` WHERE 1=1`
	default: // "my_dept" / "my_copies" — Admin sees ALL SOPs/WIPs; regular users strictly see ONLY copies sent to them!
		if user.IsAdmin() {
			query = baseSelect + ` WHERE 1=1`
		} else {
			query = baseSelect + `
				JOIN sop_user_recipients sr ON sr.sop_id = s.id AND sr.user_id = ?
				WHERE s.status = 'APPROVED'
			`
			args = append(args, user.ID)
		}
	}

	if search != "" {
		query += ` AND (LOWER(s.doc_no) LIKE ? OR LOWER(s.title) LIKE ? OR LOWER(s.creator_name_snapshot) LIKE ? OR LOWER(COALESCE(s.related_sop,'')) LIKE ?)`
		args = append(args, like, like, like, like)
	}
	query += ` ORDER BY s.updated_at DESC`

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}

	out := make([]models.SOP, 0, len(ids))
	for _, id := range ids {
		sop, err := s.GetSOPByID(id)
		if err == nil {
			for _, ack := range sop.Acknowledgments {
				if ack.UserID == user.ID {
					sop.IsAcknowledged = true
					break
				}
			}
			out = append(out, *sop)
		}
	}
	return out, nil
}

type DashboardCounts struct {
	ToApprove       int
	MyReturned      int
	MyPending       int
	MyApproved      int
	MyDeptCopies    int
	AllDocuments    int
	SOPLibraryCount int
	WIPLibraryCount int
	PrevSOPCount    int
	PrevWIPCount    int
	FormsCount      int
	UnreadNotifs    int
}

func (s *Service) GetDashboardCounts(user *models.User) DashboardCounts {
	var c DashboardCounts
	_ = s.db.QueryRow(`
		SELECT COUNT(DISTINCT s.id)
		FROM sops s
		JOIN sop_approvals a ON a.sop_id = s.id
		WHERE s.status = 'PENDING_APPROVAL'
		  AND a.user_id = ?
		  AND a.status = 'PENDING'
		  AND a.step_order = (SELECT MIN(a2.step_order) FROM sop_approvals a2 WHERE a2.sop_id = s.id AND a2.status = 'PENDING')
	`, user.ID).Scan(&c.ToApprove)

	_ = s.db.QueryRow(`SELECT COUNT(*) FROM sops WHERE created_by = ? AND status = 'RETURNED'`, user.ID).Scan(&c.MyReturned)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM sops WHERE created_by = ? AND status = 'PENDING_APPROVAL'`, user.ID).Scan(&c.MyPending)

	_ = s.db.QueryRow(`
		SELECT COUNT(DISTINCT s.id)
		FROM sops s
		LEFT JOIN sop_approvals a ON a.sop_id = s.id AND a.user_id = ? AND a.status = 'APPROVED'
		WHERE s.status = 'APPROVED' AND (s.created_by = ? OR a.id IS NOT NULL)
	`, user.ID, user.ID).Scan(&c.MyApproved)

	if user.IsAdmin() {
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM sops`).Scan(&c.AllDocuments)
		c.MyDeptCopies = c.AllDocuments
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM sops WHERE COALESCE(NULLIF(doc_type, ''), 'SOP') = 'SOP' AND is_previous = 0 AND status != 'SUPERSEDED'`).Scan(&c.SOPLibraryCount)
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM sops WHERE doc_type = 'WIP' AND is_previous = 0 AND status != 'SUPERSEDED'`).Scan(&c.WIPLibraryCount)
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM sops WHERE COALESCE(NULLIF(doc_type, ''), 'SOP') = 'SOP' AND (is_previous = 1 OR status = 'SUPERSEDED')`).Scan(&c.PrevSOPCount)
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM sops WHERE doc_type = 'WIP' AND (is_previous = 1 OR status = 'SUPERSEDED')`).Scan(&c.PrevWIPCount)
	} else {
		_ = s.db.QueryRow(`
			SELECT COUNT(DISTINCT s.id)
			FROM sops s
			JOIN sop_user_recipients sr ON sr.sop_id = s.id AND sr.user_id = ?
			WHERE s.status = 'APPROVED'
		`, user.ID).Scan(&c.MyDeptCopies)
		_ = s.db.QueryRow(`
			SELECT COUNT(DISTINCT s.id)
			FROM sops s
			LEFT JOIN sop_user_recipients sr ON sr.sop_id = s.id AND sr.user_id = ?
			WHERE COALESCE(NULLIF(s.doc_type, ''), 'SOP') = 'SOP' AND s.is_previous = 0 AND s.status = 'APPROVED' AND (sr.user_id IS NOT NULL OR s.created_by = ?)
		`, user.ID, user.ID).Scan(&c.SOPLibraryCount)
		_ = s.db.QueryRow(`
			SELECT COUNT(DISTINCT s.id)
			FROM sops s
			LEFT JOIN sop_user_recipients sr ON sr.sop_id = s.id AND sr.user_id = ?
			WHERE s.doc_type = 'WIP' AND s.is_previous = 0 AND s.status = 'APPROVED' AND (sr.user_id IS NOT NULL OR s.created_by = ?)
		`, user.ID, user.ID).Scan(&c.WIPLibraryCount)
		_ = s.db.QueryRow(`
			SELECT COUNT(DISTINCT s.id)
			FROM sops s
			LEFT JOIN sop_user_recipients sr ON sr.sop_id = s.id AND sr.user_id = ?
			WHERE COALESCE(NULLIF(s.doc_type, ''), 'SOP') = 'SOP' AND (s.is_previous = 1 OR s.status = 'SUPERSEDED') AND s.status IN ('APPROVED', 'SUPERSEDED') AND (sr.user_id IS NOT NULL OR s.created_by = ?)
		`, user.ID, user.ID).Scan(&c.PrevSOPCount)
		_ = s.db.QueryRow(`
			SELECT COUNT(DISTINCT s.id)
			FROM sops s
			LEFT JOIN sop_user_recipients sr ON sr.sop_id = s.id AND sr.user_id = ?
			WHERE s.doc_type = 'WIP' AND (s.is_previous = 1 OR s.status = 'SUPERSEDED') AND s.status IN ('APPROVED', 'SUPERSEDED') AND (sr.user_id IS NOT NULL OR s.created_by = ?)
		`, user.ID, user.ID).Scan(&c.PrevWIPCount)
	}

	if user.IsAdmin() {
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM form_attachments`).Scan(&c.FormsCount)
	} else {
		_ = s.db.QueryRow(`
			SELECT COUNT(DISTINCT f.id)
			FROM form_attachments f
			LEFT JOIN form_attachment_recipients r ON r.form_id = f.id AND r.user_id = ?
			WHERE (f.is_public_all = 1 OR f.uploaded_by = ? OR r.user_id IS NOT NULL)
		`, user.ID, user.ID).Scan(&c.FormsCount)
	}

	_ = s.db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE user_id = ? AND is_read = 0`, user.ID).Scan(&c.UnreadNotifs)
	return c
}

func (s *Service) notifyDistributedRecipients(sopID int64, docNo, title string, senderID int64) {
	rows, err := s.db.Query(`
		SELECT DISTINCT u.id
		FROM users u
		JOIN sop_user_recipients sr ON sr.user_id = u.id
		WHERE u.is_active = 1 AND u.id != ? AND sr.sop_id = ?
	`, senderID, sopID)
	if err != nil {
		return
	}
	defer rows.Close()

	var uids []int64
	for rows.Next() {
		var uid int64
		if err := rows.Scan(&uid); err == nil {
			uids = append(uids, uid)
		}
	}
	for _, uid := range uids {
		s.createNotification(uid, &sopID, "New Approved SOP Copy Received",
			fmt.Sprintf("SOP %s — %s has been approved and sent to you. Please review and acknowledge.", docNo, title), "info")
	}
}

func (s *Service) createNotification(userID int64, sopID *int64, title, message, kind string) {
	_, _ = s.db.Exec(`
		INSERT INTO notifications (user_id, sop_id, title, message, kind, is_read, created_at)
		VALUES (?, ?, ?, ?, ?, 0, ?)
	`, userID, sopID, title, message, kind, time.Now())
}

func (s *Service) logAudit(userID *int64, userName string, sopID *int64, docNo, action, details, ip string) {
	_, _ = s.db.Exec(`
		INSERT INTO audit_logs (user_id, user_name, sop_id, sop_doc_no, action, details, ip_address, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, userID, userName, sopID, docNo, action, details, ip, time.Now())
}

func (s *Service) fetchUsersByIDs(ids []int64) ([]models.User, error) {
	out := make([]models.User, 0, len(ids))
	for _, id := range ids {
		var u models.User
		var isAp, isAct int
		err := s.db.QueryRow(`
			SELECT u.id, u.employee_no, u.full_name, u.email, u.position,
			       u.department_id, d.name, d.code, u.role, u.is_approver, u.signature_path, u.is_active
			FROM users u
			JOIN departments d ON d.id = u.department_id
			WHERE u.id = ? AND u.is_active = 1
		`, id).Scan(&u.ID, &u.EmployeeNo, &u.FullName, &u.Email, &u.Position,
			&u.DepartmentID, &u.DepartmentName, &u.DepartmentCode, &u.Role, &isAp, &u.SignaturePath, &isAct)
		if err != nil {
			continue
		}
		u.IsApprover = isAp == 1
		u.IsActive = isAct == 1
		out = append(out, u)
	}
	return out, nil
}

func dedupeInt64(in []int64) []int64 {
	seen := make(map[int64]bool, len(in))
	out := make([]int64, 0, len(in))
	for _, v := range in {
		if v > 0 && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}
