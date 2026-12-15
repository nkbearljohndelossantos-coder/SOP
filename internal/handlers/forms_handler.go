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
	"nkb-sop-system/internal/models"
)

var allowedFormExts = map[string]string{
	".pdf":  "application/pdf",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".doc":  "application/msword",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".xls":  "application/vnd.ms-excel",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
}

func (a *App) HandleFormsPage(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	category := strings.TrimSpace(r.URL.Query().Get("category"))
	if category != "Form" && category != "Attachment" {
		category = ""
	}
	search := strings.TrimSpace(r.URL.Query().Get("q"))

	items := a.listFormAttachments(u, category, search)

	a.render(w, r, "forms.html", PageData{
		Title:     "Form & Attachments",
		ActiveNav: "forms",
		Data: map[string]any{
			"Category": category,
			"Search":   search,
			"Items":    items,
			"AllUsers": a.ListAllUsers(),
		},
	})
}

func (a *App) HandleFormsUpload(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	if err := r.ParseMultipartForm(25 << 20); err != nil {
		a.setFlashError(w, "File too large (maximum 25 MB).")
		http.Redirect(w, r, "/forms", http.StatusSeeOther)
		return
	}

	file, hdr, err := r.FormFile("attachment_file")
	if err != nil {
		a.setFlashError(w, "Please choose a Form or Attachment file to upload.")
		http.Redirect(w, r, "/forms", http.StatusSeeOther)
		return
	}
	defer file.Close()

	ext := strings.ToLower(filepath.Ext(hdr.Filename))
	mimeType, ok := allowedFormExts[ext]
	if !ok {
		a.setFlashError(w, "Unsupported file type. Allowed formats: PDF, Word (.docx/.doc), Excel (.xlsx/.xls), PowerPoint (.pptx), PNG, JPG.")
		http.Redirect(w, r, "/forms", http.StatusSeeOther)
		return
	}

	category := strings.TrimSpace(r.FormValue("category"))
	if category != "Attachment" {
		category = "Form"
	}
	formNo := strings.ToUpper(strings.TrimSpace(r.FormValue("form_no")))
	title := strings.TrimSpace(r.FormValue("title"))
	relatedDoc := strings.TrimSpace(r.FormValue("related_doc_no"))
	revNo := strings.TrimSpace(r.FormValue("revision_no"))
	if revNo == "" {
		revNo = "00"
	}
	desc := strings.TrimSpace(r.FormValue("description"))
	visibility := r.FormValue("visibility") // "all" or "selected"
	recipientIDs := parseInt64Slice(r.Form["recipient_user_ids"])

	if formNo == "" || title == "" {
		a.setFlashError(w, "Form/Attachment No. and Title are required.")
		http.Redirect(w, r, "/forms", http.StatusSeeOther)
		return
	}
	isPublicAll := 1
	if visibility == "selected" {
		if len(recipientIDs) == 0 {
			a.setFlashError(w, "Please select at least one recipient User when restricting access to Selected Users Only.")
			http.Redirect(w, r, "/forms", http.StatusSeeOther)
			return
		}
		isPublicAll = 0
	}

	data, err := io.ReadAll(io.LimitReader(file, 25<<20))
	if err != nil {
		a.setFlashError(w, "Failed to read uploaded file.")
		http.Redirect(w, r, "/forms", http.StatusSeeOther)
		return
	}

	safeName := fmt.Sprintf("frm_%d_%d%s", u.ID, time.Now().UnixNano(), ext)
	if err := os.WriteFile(filepath.Join(a.Cfg.FormsDir, safeName), data, 0o644); err != nil {
		a.setFlashError(w, "Failed to save uploaded file.")
		http.Redirect(w, r, "/forms", http.StatusSeeOther)
		return
	}

	now := time.Now()
	tx, err := a.DB.Begin()
	if err != nil {
		a.setFlashError(w, "Database error.")
		http.Redirect(w, r, "/forms", http.StatusSeeOther)
		return
	}
	defer tx.Rollback()

	res, err := tx.Exec(`
		INSERT INTO form_attachments (
			form_no, title, category, related_doc_no, revision_no, description,
			file_name, file_path, file_size, mime_type,
			uploaded_by, uploader_name, uploader_position, is_public_all, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, formNo, title, category, relatedDoc, revNo, desc,
		hdr.Filename, safeName, int64(len(data)), mimeType,
		u.ID, u.FullName, u.Position, isPublicAll, now)
	if err != nil {
		a.setFlashError(w, "Failed to save Form/Attachment record: "+err.Error())
		http.Redirect(w, r, "/forms", http.StatusSeeOther)
		return
	}
	formID, _ := res.LastInsertId()

	if isPublicAll == 0 {
		for _, uid := range recipientIDs {
			_, _ = tx.Exec(`INSERT OR IGNORE INTO form_attachment_recipients (form_id, user_id) VALUES (?, ?)`, formID, uid)
		}
	}

	if err := tx.Commit(); err != nil {
		a.setFlashError(w, "Failed to commit upload.")
		http.Redirect(w, r, "/forms", http.StatusSeeOther)
		return
	}

	_, _ = a.DB.Exec(`INSERT INTO audit_logs (user_id, user_name, sop_doc_no, action, details, ip_address) VALUES (?, ?, ?, 'FORM_ATTACHMENT_UPLOADED', ?, ?)`,
		u.ID, u.FullName, formNo, fmt.Sprintf("Uploaded %s %s — %s (%s)", category, formNo, title, hdr.Filename), auth.ClientIP(r))

	a.setFlashSuccess(w, fmt.Sprintf("%s %s (%s) uploaded successfully!", category, formNo, title))
	http.Redirect(w, r, "/forms", http.StatusSeeOther)
}

func (a *App) HandleFormsFile(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	item, err := a.getFormAttachmentByID(id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if !a.canAccessFormAttachment(u, item) {
		http.Error(w, "403 Forbidden: You do not have permission to access this Form/Attachment.", http.StatusForbidden)
		return
	}

	fullPath := filepath.Join(a.Cfg.FormsDir, filepath.Base(item.FilePath))
	if _, err := os.Stat(fullPath); err != nil {
		http.NotFound(w, r)
		return
	}

	disp := "attachment"
	if r.URL.Query().Get("inline") == "1" && item.CanPreviewInline() {
		disp = "inline"
	}
	safeOrig := strings.ReplaceAll(item.FileName, `"`, "")
	w.Header().Set("Content-Type", item.MimeType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disp, safeOrig))
	http.ServeFile(w, r, fullPath)
}

func (a *App) HandleFormsDelete(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	item, err := a.getFormAttachmentByID(id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if item.UploadedBy != u.ID && !u.IsAdmin() {
		http.Error(w, "403 Forbidden: Only the uploader or System Admin can delete this item.", http.StatusForbidden)
		return
	}

	_, _ = a.DB.Exec(`DELETE FROM form_attachments WHERE id = ?`, id)
	_ = os.Remove(filepath.Join(a.Cfg.FormsDir, filepath.Base(item.FilePath)))

	_, _ = a.DB.Exec(`INSERT INTO audit_logs (user_id, user_name, sop_doc_no, action, details, ip_address) VALUES (?, ?, ?, 'FORM_ATTACHMENT_DELETED', ?, ?)`,
		u.ID, u.FullName, item.FormNo, fmt.Sprintf("Deleted %s %s — %s", item.Category, item.FormNo, item.Title), auth.ClientIP(r))

	a.setFlashSuccess(w, fmt.Sprintf("Deleted %s %s.", item.Category, item.FormNo))
	http.Redirect(w, r, "/forms", http.StatusSeeOther)
}

func (a *App) canAccessFormAttachment(u *models.User, item *models.FormAttachment) bool {
	if u == nil || item == nil {
		return false
	}
	if u.IsAdmin() || item.IsPublicAll || item.UploadedBy == u.ID {
		return true
	}
	var cnt int
	_ = a.DB.QueryRow(`SELECT COUNT(*) FROM form_attachment_recipients WHERE form_id = ? AND user_id = ?`, item.ID, u.ID).Scan(&cnt)
	return cnt > 0
}

func (a *App) getFormAttachmentByID(id int64) (*models.FormAttachment, error) {
	var f models.FormAttachment
	var pub int
	err := a.DB.QueryRow(`
		SELECT id, form_no, title, category, related_doc_no, revision_no, description,
		       file_name, file_path, file_size, mime_type,
		       uploaded_by, uploader_name, uploader_position, is_public_all, created_at
		FROM form_attachments WHERE id = ?
	`, id).Scan(&f.ID, &f.FormNo, &f.Title, &f.Category, &f.RelatedDocNo, &f.RevisionNo, &f.Description,
		&f.FileName, &f.FilePath, &f.FileSize, &f.MimeType,
		&f.UploadedBy, &f.UploaderName, &f.UploaderPosition, &pub, &f.CreatedAt)
	if err != nil {
		return nil, err
	}
	f.IsPublicAll = pub == 1
	f.UploaderName = models.FormatProperName(f.UploaderName)
	f.UploaderPosition = models.FormatProperPosition(f.UploaderPosition)
	return &f, nil
}

func (a *App) listFormAttachments(u *models.User, category, search string) []models.FormAttachment {
	var query string
	var args []any

	if u.IsAdmin() {
		query = `
			SELECT id, form_no, title, category, related_doc_no, revision_no, description,
			       file_name, file_path, file_size, mime_type,
			       uploaded_by, uploader_name, uploader_position, is_public_all, created_at
			FROM form_attachments
			WHERE 1=1
		`
	} else {
		query = `
			SELECT DISTINCT f.id, f.form_no, f.title, f.category, f.related_doc_no, f.revision_no, f.description,
			       f.file_name, f.file_path, f.file_size, f.mime_type,
			       f.uploaded_by, f.uploader_name, f.uploader_position, f.is_public_all, f.created_at
			FROM form_attachments f
			LEFT JOIN form_attachment_recipients r ON r.form_id = f.id AND r.user_id = ?
			WHERE (f.is_public_all = 1 OR f.uploaded_by = ? OR r.user_id IS NOT NULL)
		`
		args = append(args, u.ID, u.ID)
	}

	if category != "" {
		query += ` AND category = ?`
		args = append(args, category)
	}
	if search != "" {
		like := "%" + strings.ToLower(search) + "%"
		query += ` AND (LOWER(form_no) LIKE ? OR LOWER(title) LIKE ? OR LOWER(related_doc_no) LIKE ? OR LOWER(uploader_name) LIKE ?)`
		args = append(args, like, like, like, like)
	}
	query += ` ORDER BY created_at DESC`

	rows, err := a.DB.Query(query, args...)
	if err != nil {
		return nil
	}
	var out []models.FormAttachment
	for rows.Next() {
		var f models.FormAttachment
		var pub int
		if err := rows.Scan(&f.ID, &f.FormNo, &f.Title, &f.Category, &f.RelatedDocNo, &f.RevisionNo, &f.Description,
			&f.FileName, &f.FilePath, &f.FileSize, &f.MimeType,
			&f.UploadedBy, &f.UploaderName, &f.UploaderPosition, &pub, &f.CreatedAt); err == nil {
			f.IsPublicAll = pub == 1
			f.UploaderName = models.FormatProperName(f.UploaderName)
			f.UploaderPosition = models.FormatProperPosition(f.UploaderPosition)
			out = append(out, f)
		}
	}
	_ = rows.Close()
	return out
}
