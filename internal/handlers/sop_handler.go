package handlers

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"nkb-sop-system/internal/auth"
	"nkb-sop-system/internal/docx"
	"nkb-sop-system/internal/models"
	"nkb-sop-system/internal/workflow"
)

func (a *App) HandleDownloadOfficialTemplate(w http.ResponseWriter, r *http.Request) {
	data, err := docx.GenerateOfficialTemplate(a.LogoPNG, docx.TemplateDefaults{
		Title:         "[ENTER SOP TITLE HERE]",
		DocNo:         "SOP-",
		RevisionNo:    "00",
		Supersedes:    "nil",
		EffectiveDate: "",
	})
	if err != nil {
		http.Error(w, "Failed to generate official NKB SOP template", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	w.Header().Set("Content-Disposition", `attachment; filename="NKB_Official_SOP_Format.docx"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}

func (a *App) HandleDownloadOfficialWIPTemplate(w http.ResponseWriter, r *http.Request) {
	data, err := docx.GenerateOfficialWIPTemplate(a.LogoPNG, docx.WIPTemplateDefaults{
		Title:      "[ENTER WIP TITLE HERE]",
		DocNo:      "WIP-",
		RelatedSOP: "SOP-",
		RevisionNo: "00",
		Supersedes: "nil",
	})
	if err != nil {
		http.Error(w, "Failed to generate official NKB WIP template", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	w.Header().Set("Content-Disposition", `attachment; filename="NKB_Official_WIP_Format.docx"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}

func (a *App) HandleSOPList(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	tab := r.URL.Query().Get("tab")
	if tab == "" {
		tab = "sop"
	}
	if tab == "all_admin" && !u.IsAdmin() {
		tab = "sop"
	}
	search := r.URL.Query().Get("q")
	docFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("type")))

	sops, err := a.Workflow.ListSOPsForUser(u, tab, search)
	if err != nil {
		a.setFlashError(w, err.Error())
		sops = nil
	}

	// Only apply manual type filter on mixed queue tabs (SOP/WIP/Previous tabs are already strictly separated)
	isSeparatedLib := tab == "sop" || tab == "wip" || tab == "previous_sop" || tab == "previous_wip"
	if !isSeparatedLib && (docFilter == models.DocTypeSOP || docFilter == models.DocTypeWIP) {
		filtered := make([]models.SOP, 0, len(sops))
		for _, item := range sops {
			if strings.EqualFold(item.DocType, docFilter) {
				filtered = append(filtered, item)
			}
		}
		sops = filtered
	} else {
		docFilter = ""
	}

	activeNav := "lib_sop"
	pageTitle := "SOP Library"
	switch tab {
	case "sop":
		activeNav = "lib_sop"
		pageTitle = "SOP Library"
	case "wip":
		activeNav = "lib_wip"
		pageTitle = "WIP Library (Work Instruction Procedures)"
	case "previous_sop":
		activeNav = "lib_prev_sop"
		pageTitle = "Previous SOP Library"
	case "previous_wip":
		activeNav = "lib_prev_wip"
		pageTitle = "Previous WIP Library"
	case "to_approve":
		activeNav = "approvals"
		pageTitle = "For My Approval"
	case "my_returned":
		activeNav = "lib_sop"
		pageTitle = "Returned for Revision"
	case "my_pending":
		activeNav = "lib_sop"
		pageTitle = "My Pending Submissions"
	case "my_approved":
		activeNav = "lib_sop"
		pageTitle = "My Approved List"
	default:
		activeNav = "lib_sop"
		pageTitle = "Document Library"
	}

	a.render(w, r, "sops.html", PageData{
		Title:     pageTitle,
		ActiveNav: activeNav,
		Data: map[string]any{
			"Tab":            tab,
			"Search":         search,
			"DocFilter":      docFilter,
			"IsSeparatedLib": isSeparatedLib,
			"SOPs":           sops,
		},
	})
}

func (a *App) HandleSOPUploadPage(w http.ResponseWriter, r *http.Request) {
	docType := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("type")))
	if docType != models.DocTypeWIP {
		docType = models.DocTypeSOP
	}
	defaultDoc := "SOP-"
	if docType == models.DocTypeWIP {
		defaultDoc = "WIP-"
	}
	a.render(w, r, "sop_upload.html", PageData{
		Title:     "Upload SOP / WIP (Official NKB Format)",
		ActiveNav: "upload",
		Data: map[string]any{
			"DocType":     docType,
			"Approvers":   a.ListApprovers(),
			"AllUsers":    a.ListAllUsers(),
			"DefaultDate": time.Now().Format("January 2, 2006"),
			"DefaultDoc":  defaultDoc,
		},
	})
}

func (a *App) HandleSOPUploadSubmit(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	if err := r.ParseMultipartForm(25 << 20); err != nil {
		a.setFlashError(w, "File too large (maximum 25 MB).")
		http.Redirect(w, r, "/sops/upload", http.StatusSeeOther)
		return
	}

	file, hdr, err := r.FormFile("sop_file")
	if err != nil {
		a.setFlashError(w, "Please select an Official NKB Word (.docx) SOP file to upload.")
		http.Redirect(w, r, "/sops/upload", http.StatusSeeOther)
		return
	}
	defer file.Close()

	if !strings.HasSuffix(strings.ToLower(hdr.Filename), ".docx") {
		a.setFlashError(w, "Microsoft Word (.docx) files using the Official NKB Format are required.")
		http.Redirect(w, r, "/sops/upload", http.StatusSeeOther)
		return
	}

	fileBytes, err := io.ReadAll(io.LimitReader(file, 25<<20))
	if err != nil {
		a.setFlashError(w, "Failed to read uploaded file.")
		http.Redirect(w, r, "/sops/upload", http.StatusSeeOther)
		return
	}

	// Support ordered approver IDs (comma-separated from UI order tracker, falling back to checkbox slice)
	approverOrder := strings.TrimSpace(r.FormValue("approver_order"))
	var approverIDs []int64
	if approverOrder != "" {
		approverIDs = parseInt64Slice(strings.Split(approverOrder, ","))
	} else {
		approverIDs = parseInt64Slice(r.Form["approver_ids"])
	}

	finalApproverID, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("final_approver_id")), 10, 64)
	docType := strings.ToUpper(strings.TrimSpace(r.FormValue("doc_type")))
	if docType != models.DocTypeWIP {
		docType = models.DocTypeSOP
	}

	sop, err := a.Workflow.SubmitSOP(u, workflow.SubmitInput{
		DocType:         docType,
		DocNo:           r.FormValue("doc_no"),
		RelatedSOP:      r.FormValue("related_sop"),
		Title:           r.FormValue("title"),
		RevisionNo:      r.FormValue("revision_no"),
		Supersedes:      r.FormValue("supersedes"),
		EffectiveDate:   r.FormValue("effective_date"),
		ReasonOfChanges: r.FormValue("reason_of_changes"),
		SignLayout:      r.FormValue("sign_layout"),
		FileName:        hdr.Filename,
		FileBytes:       fileBytes,
		ApproverIDs:     approverIDs,
		FinalApproverID: finalApproverID,
		IPAddress:       auth.ClientIP(r),
	})
	if err != nil {
		a.setFlashError(w, err.Error())
		redir := "/sops/upload"
		if docType == models.DocTypeWIP {
			redir = "/sops/upload?type=WIP"
		}
		http.Redirect(w, r, redir, http.StatusSeeOther)
		return
	}

	a.setFlashSuccess(w, fmt.Sprintf("%s %s uploaded, converted to Official NKB PDF with your E-Signature, and routed for approval!", sop.DocType, sop.DocNo))
	http.Redirect(w, r, fmt.Sprintf("/sops/%d", sop.ID), http.StatusSeeOther)
}

func (a *App) HandleSOPUploadPreviousPage(w http.ResponseWriter, r *http.Request) {
	a.render(w, r, "sop_upload_previous.html", PageData{
		Title:     "Upload Previous SOP (Already Approved)",
		ActiveNav: "upload_previous",
		Data: map[string]any{
			"AllUsers":    a.ListAllUsers(),
			"DefaultDate": time.Now().Format("January 2, 2006"),
		},
	})
}

func (a *App) HandleSOPUploadPreviousSubmit(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	if err := r.ParseMultipartForm(25 << 20); err != nil {
		a.setFlashError(w, "File too large (maximum 25 MB).")
		http.Redirect(w, r, "/sops/upload-previous", http.StatusSeeOther)
		return
	}

	file, hdr, err := r.FormFile("sop_file")
	if err != nil {
		a.setFlashError(w, "Please select a PDF (.pdf) or Word (.docx) file of the Previous SOP.")
		http.Redirect(w, r, "/sops/upload-previous", http.StatusSeeOther)
		return
	}
	defer file.Close()

	fileBytes, err := io.ReadAll(io.LimitReader(file, 25<<20))
	if err != nil {
		a.setFlashError(w, "Failed to read uploaded file.")
		http.Redirect(w, r, "/sops/upload-previous", http.StatusSeeOther)
		return
	}

	targetUserIDs := parseInt64Slice(r.Form["target_user_ids"])

	sop, err := a.Workflow.SubmitPreviousSOP(u, workflow.SubmitPreviousInput{
		DocType:         r.FormValue("doc_type"),
		DocNo:           r.FormValue("doc_no"),
		RelatedSOP:      r.FormValue("related_sop"),
		Title:           r.FormValue("title"),
		RevisionNo:      r.FormValue("revision_no"),
		Supersedes:      r.FormValue("supersedes"),
		IssueDate:       r.FormValue("issue_date"),
		EffectiveDate:   r.FormValue("effective_date"),
		ReasonOfChanges: r.FormValue("reason_of_changes"),
		SignLayout:      r.FormValue("sign_layout"),
		FileName:        hdr.Filename,
		FileBytes:       fileBytes,
		TargetUserIDs:   targetUserIDs,
		IPAddress:       auth.ClientIP(r),
	})
	if err != nil {
		a.setFlashError(w, err.Error())
		http.Redirect(w, r, "/sops/upload-previous", http.StatusSeeOther)
		return
	}

	a.setFlashSuccess(w, fmt.Sprintf("Previous SOP %s uploaded as Approved and sent directly to the selected recipient user(s)!", sop.DocNo))
	http.Redirect(w, r, fmt.Sprintf("/sops/%d", sop.ID), http.StatusSeeOther)
}

func (a *App) HandleSOPAddRecipients(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	sopID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	userIDs := parseInt64Slice(r.Form["target_user_ids"])

	if err := a.Workflow.AddRecipientsToPreviousSOP(u, sopID, userIDs, auth.ClientIP(r)); err != nil {
		a.setFlashError(w, err.Error())
	} else {
		a.setFlashSuccess(w, "Previous SOP copy sent to the selected additional user(s)!")
	}
	http.Redirect(w, r, fmt.Sprintf("/sops/%d", sopID), http.StatusSeeOther)
}

func (a *App) HandleSOPDetail(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	sopID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	allowed, err := a.Workflow.CanUserAccessSOP(u, sopID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if !allowed {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<!DOCTYPE html><html><head><meta charset="UTF-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Access Restricted — NKB SOP</title><link rel="stylesheet" href="/static/css/app.css"></head><body style="display:flex;align-items:center;justify-content:center;min-height:100vh;padding:20px;"><div class="card" style="max-width:460px;width:100%;text-align:center;"><div class="card-body"><span class="badge badge-danger" style="margin-bottom:10px;">403 Access Restricted</span><h2 style="margin:6px 0 8px;">Access Denied — No Copy Available</h2><p style="color:#475569;font-size:14px;margin:0 0 18px;">This SOP was not distributed to your account. Only the Sender and selected Approvers have access to a copy in the System.</p><a href="/" class="btn btn-primary">Back to Dashboard</a></div></div></body></html>`))
		return
	}

	sop, err := a.Workflow.GetSOPByID(sopID)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	activeStep := a.Workflow.ActiveApprovalStep(sop)
	canSignNow := activeStep != nil && activeStep.UserID == u.ID
	canResubmit := sop.Status == models.SOPStatusReturned && (sop.CreatedBy == u.ID || u.IsAdmin())

	isAcked := false
	for _, ack := range sop.Acknowledgments {
		if ack.UserID == u.ID {
			isAcked = true
			break
		}
	}

	var selectedApproverIDs []int64
	for _, ap := range sop.Approvals {
		selectedApproverIDs = append(selectedApproverIDs, ap.UserID)
	}
	var selectedDeptIDs []int64
	for _, d := range sop.TargetDepts {
		selectedDeptIDs = append(selectedDeptIDs, d.ID)
	}

	a.render(w, r, "sop_detail.html", PageData{
		Title:     sop.DocNo + " — " + sop.Title,
		ActiveNav: "sops",
		Data: map[string]any{
			"SOP":                 sop,
			"ActiveStep":          activeStep,
			"CanSignNow":          canSignNow,
			"CanResubmit":         canResubmit,
			"CanRevise":           sop.Status == models.SOPStatusApproved || sop.Status == models.SOPStatusSuperseded || sop.IsPrevious,
			"CanChangeSignLayout": !sop.IsPrevious && (sop.CreatedBy == u.ID || u.IsAdmin()),
			"CanManageRecipients": sop.IsPrevious && (sop.CreatedBy == u.ID || u.IsAdmin()),
			"IsDocxSource":        strings.HasSuffix(strings.ToLower(sop.SourceFileName), ".docx"),
			"IsAcknowledged":      isAcked,
			"Approvers":           a.ListApprovers(),
			"AllUsers":            a.ListAllUsers(),
			"Departments":         a.ListDepartments(),
			"SelectedApproverIDs": selectedApproverIDs,
			"SelectedDeptIDs":     selectedDeptIDs,
		},
	})
}

func (a *App) HandleSOPViewPDF(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	sopID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	// STRICT COPY ISOLATION CHECK
	allowed, err := a.Workflow.CanUserAccessSOP(u, sopID)
	if err != nil || !allowed {
		http.Error(w, "403 Forbidden: Access denied — this SOP was not distributed to you.", http.StatusForbidden)
		return
	}

	sop, err := a.Workflow.GetSOPByID(sopID)
	if err != nil || sop.CurrentPDFPath == "" {
		http.NotFound(w, r)
		return
	}

	fullPath := filepath.Join(a.Cfg.PDFDir, filepath.Base(sop.CurrentPDFPath))
	if _, err := os.Stat(fullPath); err != nil {
		http.NotFound(w, r)
		return
	}

	safeFilename := strings.ReplaceAll(sop.DocNo, " ", "_") + "_Rev" + sop.RevisionNo + ".pdf"
	disp := "inline"
	if r.URL.Query().Get("download") == "1" {
		disp = "attachment"
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disp, safeFilename))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, fullPath)
}

func (a *App) HandleSOPDownloadDocx(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	sopID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	sop, err := a.Workflow.GetSOPByID(sopID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if sop.CreatedBy != u.ID && !u.IsAdmin() {
		http.Error(w, "403 Forbidden: Only the SOP sender or Admin can download the editable Word source file.", http.StatusForbidden)
		return
	}

	fullPath := filepath.Join(a.Cfg.UploadDir, filepath.Base(sop.SourceFilePath))
	if _, err := os.Stat(fullPath); err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, sop.SourceFileName))
	http.ServeFile(w, r, fullPath)
}

func (a *App) HandleSOPApprove(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	sopID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	remarks := r.FormValue("remarks")
	pin := r.FormValue("signing_pin")

	sop, err := a.Workflow.ApproveSOP(u, sopID, remarks, pin, auth.ClientIP(r))
	if err != nil {
		a.setFlashError(w, err.Error())
		http.Redirect(w, r, fmt.Sprintf("/sops/%d", sopID), http.StatusSeeOther)
		return
	}

	if sop.Status == models.SOPStatusApproved {
		a.setFlashSuccess(w, fmt.Sprintf("SOP %s APPROVED & E-Signed! Copies have been distributed exclusively to the selected users.", sop.DocNo))
	} else {
		a.setFlashSuccess(w, fmt.Sprintf("Your E-Signature has been stamped onto SOP %s and forwarded to the next Approver.", sop.DocNo))
	}
	http.Redirect(w, r, fmt.Sprintf("/sops/%d", sopID), http.StatusSeeOther)
}

func (a *App) HandleSOPReturn(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	sopID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	remarks := r.FormValue("remarks")

	sop, err := a.Workflow.ReturnSOP(u, sopID, remarks, auth.ClientIP(r))
	if err != nil {
		a.setFlashError(w, err.Error())
		http.Redirect(w, r, fmt.Sprintf("/sops/%d", sopID), http.StatusSeeOther)
		return
	}

	a.setFlashSuccess(w, fmt.Sprintf("SOP %s has been returned to %s for revision.", sop.DocNo, sop.CreatorName))
	http.Redirect(w, r, fmt.Sprintf("/sops/%d", sopID), http.StatusSeeOther)
}

func (a *App) HandleSOPResubmit(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	sopID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseMultipartForm(25 << 20); err != nil {
		a.setFlashError(w, "File too large (max 25 MB).")
		http.Redirect(w, r, fmt.Sprintf("/sops/%d", sopID), http.StatusSeeOther)
		return
	}

	file, hdr, err := r.FormFile("sop_file")
	if err != nil {
		a.setFlashError(w, "Please upload your revised Official NKB Word (.docx) file.")
		http.Redirect(w, r, fmt.Sprintf("/sops/%d", sopID), http.StatusSeeOther)
		return
	}
	defer file.Close()

	if !strings.HasSuffix(strings.ToLower(hdr.Filename), ".docx") {
		a.setFlashError(w, "Only Official NKB Word (.docx) files are accepted.")
		http.Redirect(w, r, fmt.Sprintf("/sops/%d", sopID), http.StatusSeeOther)
		return
	}

	fileBytes, err := io.ReadAll(io.LimitReader(file, 25<<20))
	if err != nil {
		a.setFlashError(w, "Failed to read revised file.")
		http.Redirect(w, r, fmt.Sprintf("/sops/%d", sopID), http.StatusSeeOther)
		return
	}

	_, err = a.Workflow.ResubmitSOP(u, sopID, workflow.SubmitInput{
		DocNo:           r.FormValue("doc_no"),
		Title:           r.FormValue("title"),
		RevisionNo:      r.FormValue("revision_no"),
		Supersedes:      r.FormValue("supersedes"),
		EffectiveDate:   r.FormValue("effective_date"),
		ReasonOfChanges: r.FormValue("reason_of_changes"),
		SignLayout:      r.FormValue("sign_layout"),
		FileName:        hdr.Filename,
		FileBytes:       fileBytes,
		ApproverIDs:     parseInt64Slice(r.Form["approver_ids"]),
		TargetUserIDs:   parseInt64Slice(r.Form["target_user_ids"]),
		IPAddress:       auth.ClientIP(r),
	})
	if err != nil {
		a.setFlashError(w, err.Error())
		http.Redirect(w, r, fmt.Sprintf("/sops/%d", sopID), http.StatusSeeOther)
		return
	}

	a.setFlashSuccess(w, "Revised SOP re-submitted, converted to Official NKB PDF, and sent back to the Approver(s)!")
	http.Redirect(w, r, fmt.Sprintf("/sops/%d", sopID), http.StatusSeeOther)
}

func (a *App) HandleSOPAcknowledge(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	sopID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := a.Workflow.AcknowledgeSOP(u, sopID, auth.ClientIP(r)); err != nil {
		a.setFlashError(w, err.Error())
	} else {
		a.setFlashSuccess(w, "Thank you! Your Read & Acknowledge record has been logged.")
	}
	http.Redirect(w, r, fmt.Sprintf("/sops/%d", sopID), http.StatusSeeOther)
}

func (a *App) HandleSOPUpdateSignLayout(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	sopID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	layout := r.FormValue("sign_layout")
	if err := a.Workflow.UpdateSignLayout(u, sopID, layout, auth.ClientIP(r)); err != nil {
		a.setFlashError(w, "Could not update Signatory Layout: "+err.Error())
	} else {
		a.setFlashSuccess(w, "PDF Signatory Block layout updated and re-rendered!")
	}
	http.Redirect(w, r, fmt.Sprintf("/sops/%d", sopID), http.StatusSeeOther)
}

func (a *App) HandleSOPRevisePage(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	sopID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	allowed, err := a.Workflow.CanUserAccessSOP(u, sopID)
	if err != nil || !allowed {
		http.Error(w, "403 Forbidden: Access denied.", http.StatusForbidden)
		return
	}
	orig, err := a.Workflow.GetSOPByID(sopID)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	// Pre-select prior reviewers & final approver (or prior target users for Previous SOP/WIP)
	preChecked := make(map[int64]bool)
	var prevFinalID int64
	if len(orig.Approvals) > 0 {
		for idx, ap := range orig.Approvals {
			if idx == len(orig.Approvals)-1 {
				prevFinalID = ap.UserID
			} else {
				preChecked[ap.UserID] = true
			}
		}
	} else {
		for _, tu := range orig.TargetUsers {
			preChecked[tu.ID] = true
		}
	}

	supersedesText := fmt.Sprintf("%s Rev.%s", orig.DocNo, orig.RevisionNo)
	activeNav := "lib_sop"
	if orig.IsWIP() {
		activeNav = "lib_wip"
	}

	a.render(w, r, "sop_revise.html", PageData{
		Title:     fmt.Sprintf("Revise %s — %s", orig.DocType, orig.DocNo),
		ActiveNav: activeNav,
		Data: map[string]any{
			"Orig":                orig,
			"NextRevision":        models.NextRevisionNo(orig.RevisionNo),
			"SupersedesText":      supersedesText,
			"IsDocxSource":        strings.HasSuffix(strings.ToLower(orig.SourceFileName), ".docx"),
			"Approvers":           a.ListApprovers(),
			"AllUsers":            a.ListAllUsers(),
			"PreChecked":          preChecked,
			"PrevFinalApproverID": prevFinalID,
			"DefaultDate":         time.Now().Format("January 2, 2006"),
		},
	})
}

func (a *App) HandleSOPReviseSubmit(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	sopID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	allowed, err := a.Workflow.CanUserAccessSOP(u, sopID)
	if err != nil || !allowed {
		http.Error(w, "403 Forbidden: Access denied.", http.StatusForbidden)
		return
	}
	orig, err := a.Workflow.GetSOPByID(sopID)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	if err := r.ParseMultipartForm(25 << 20); err != nil {
		a.setFlashError(w, "File too large (maximum 25 MB).")
		http.Redirect(w, r, fmt.Sprintf("/sops/%d/revise", sopID), http.StatusSeeOther)
		return
	}

	file, hdr, err := r.FormFile("sop_file")
	if err != nil {
		a.setFlashError(w, fmt.Sprintf("Please upload the revised Official NKB %s Word (.docx) file.", orig.DocType))
		http.Redirect(w, r, fmt.Sprintf("/sops/%d/revise", sopID), http.StatusSeeOther)
		return
	}
	defer file.Close()

	if !strings.HasSuffix(strings.ToLower(hdr.Filename), ".docx") {
		a.setFlashError(w, fmt.Sprintf("Official NKB %s Word (.docx) format is required for revisions.", orig.DocType))
		http.Redirect(w, r, fmt.Sprintf("/sops/%d/revise", sopID), http.StatusSeeOther)
		return
	}

	fileBytes, err := io.ReadAll(io.LimitReader(file, 25<<20))
	if err != nil {
		a.setFlashError(w, "Failed to read uploaded revision file.")
		http.Redirect(w, r, fmt.Sprintf("/sops/%d/revise", sopID), http.StatusSeeOther)
		return
	}

	approverOrder := strings.TrimSpace(r.FormValue("approver_order"))
	var approverIDs []int64
	if approverOrder != "" {
		approverIDs = parseInt64Slice(strings.Split(approverOrder, ","))
	} else {
		approverIDs = parseInt64Slice(r.Form["approver_ids"])
	}
	finalApproverID, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("final_approver_id")), 10, 64)

	parentID := orig.ID
	revised, err := a.Workflow.SubmitSOP(u, workflow.SubmitInput{
		DocType:         orig.DocType,
		DocNo:           r.FormValue("doc_no"),
		RelatedSOP:      r.FormValue("related_sop"),
		Title:           r.FormValue("title"),
		RevisionNo:      r.FormValue("revision_no"),
		Supersedes:      r.FormValue("supersedes"),
		ReasonOfChanges: r.FormValue("reason_of_changes"),
		SignLayout:      r.FormValue("sign_layout"),
		ParentSOPID:     &parentID,
		FileName:        hdr.Filename,
		FileBytes:       fileBytes,
		ApproverIDs:     approverIDs,
		FinalApproverID: finalApproverID,
		IPAddress:       auth.ClientIP(r),
	})
	if err != nil {
		a.setFlashError(w, err.Error())
		http.Redirect(w, r, fmt.Sprintf("/sops/%d/revise", sopID), http.StatusSeeOther)
		return
	}

	a.setFlashSuccess(w, fmt.Sprintf("Revision %s (Rev.%s) of %s submitted for approval and routed to the selected Approvers! Once Final Approved, the older version will automatically archive to Previous %s.",
		revised.DocNo, revised.RevisionNo, revised.DocType, revised.DocType))
	http.Redirect(w, r, fmt.Sprintf("/sops/%d", revised.ID), http.StatusSeeOther)
}
