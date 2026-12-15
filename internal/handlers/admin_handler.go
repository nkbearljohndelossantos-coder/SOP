package handlers

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"time"

	"nkb-sop-system/internal/auth"
	"nkb-sop-system/internal/models"
)

func (a *App) HandleAdminPage(w http.ResponseWriter, r *http.Request) {
	tab := r.URL.Query().Get("tab")
	if tab == "" {
		tab = "invites"
	}

	var logs []models.AuditLog
	if tab == "audit" {
		logs = a.listAuditLogs(100)
	}

	a.render(w, r, "admin.html", PageData{
		Title:     "System Administration",
		ActiveNav: "admin",
		Data: map[string]any{
			"Tab":           tab,
			"Users":         a.ListAllUsers(),
			"Invites":       a.listInvites(),
			"Announcements": a.listAnnouncements(false),
			"BaseURL":       BaseURL(r),
			"Departments":   a.ListDepartments(),
			"AuditLogs":     logs,
		},
	})
}

func (a *App) HandleAdminCreateDepartment(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	_ = r.ParseForm()
	code := strings.ToUpper(strings.TrimSpace(r.FormValue("code")))
	name := strings.TrimSpace(r.FormValue("name"))
	desc := strings.TrimSpace(r.FormValue("description"))

	if code == "" || name == "" {
		a.setFlashError(w, "Department Code and Name are required.")
		http.Redirect(w, r, "/admin?tab=departments", http.StatusSeeOther)
		return
	}

	_, err := a.DB.Exec(`INSERT INTO departments (code, name, description, created_at) VALUES (?, ?, ?, ?)`, code, name, desc, time.Now())
	if err != nil {
		a.setFlashError(w, "Could not add department (code or name may already exist).")
		http.Redirect(w, r, "/admin?tab=departments", http.StatusSeeOther)
		return
	}

	_, _ = a.DB.Exec(`INSERT INTO audit_logs (user_id, user_name, action, details, ip_address) VALUES (?, ?, 'DEPT_CREATED', ?, ?)`,
		u.ID, u.FullName, "Created department "+code+" - "+name, auth.ClientIP(r))

	a.setFlashSuccess(w, "Department "+name+" added successfully.")
	http.Redirect(w, r, "/admin?tab=departments", http.StatusSeeOther)
}

func (a *App) HandleAdminCreateUser(w http.ResponseWriter, r *http.Request) {
	admin := auth.CurrentUser(r)
	_ = r.ParseForm()

	empNo := strings.ToUpper(strings.TrimSpace(r.FormValue("employee_no")))
	fullName := models.FormatProperName(r.FormValue("full_name"))
	email := strings.ToLower(strings.TrimSpace(r.FormValue("email")))
	password := r.FormValue("password")
	position := models.FormatProperPosition(r.FormValue("position"))
	deptID, _ := strconv.ParseInt(r.FormValue("department_id"), 10, 64)
	if deptID <= 0 {
		_ = a.DB.QueryRow(`SELECT id FROM departments ORDER BY id ASC LIMIT 1`).Scan(&deptID)
	}
	role := r.FormValue("role")
	isApprover := 0
	if r.FormValue("is_approver") == "1" || role == models.RoleDeptHead {
		isApprover = 1
	}

	if empNo == "" || fullName == "" || email == "" || password == "" || position == "" {
		a.setFlashError(w, "All required fields must be filled out.")
		http.Redirect(w, r, "/admin?tab=users", http.StatusSeeOther)
		return
	}
	if role != models.RoleAdmin && role != models.RoleDeptHead && role != models.RoleStaff {
		role = models.RoleStaff
	}

	hash, err := auth.HashPassword(password)
	if err != nil {
		a.setFlashError(w, "Failed to hash password.")
		http.Redirect(w, r, "/admin?tab=users", http.StatusSeeOther)
		return
	}

	_, err = a.DB.Exec(`
		INSERT INTO users (employee_no, full_name, email, password_hash, position, department_id, role, is_approver, is_active, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?)
	`, empNo, fullName, email, hash, position, deptID, role, isApprover, time.Now())
	if err != nil {
		a.setFlashError(w, "Could not create user (Employee No. or Email already exists).")
		http.Redirect(w, r, "/admin?tab=users", http.StatusSeeOther)
		return
	}

	_, _ = a.DB.Exec(`INSERT INTO audit_logs (user_id, user_name, action, details, ip_address) VALUES (?, ?, 'USER_CREATED', ?, ?)`,
		admin.ID, admin.FullName, "Created user "+fullName+" ("+position+")", auth.ClientIP(r))

	a.setFlashSuccess(w, "User "+fullName+" created successfully.")
	http.Redirect(w, r, "/admin?tab=users", http.StatusSeeOther)
}

func (a *App) HandleAdminUpdateUser(w http.ResponseWriter, r *http.Request) {
	admin := auth.CurrentUser(r)
	userID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()

	empNo := strings.ToUpper(strings.TrimSpace(r.FormValue("employee_no")))
	email := strings.ToLower(strings.TrimSpace(r.FormValue("email")))
	fullName := models.FormatProperName(r.FormValue("full_name"))
	position := models.FormatProperPosition(r.FormValue("position"))
	role := r.FormValue("role")
	isApprover := 0
	if r.FormValue("is_approver") == "1" || role == models.RoleDeptHead {
		isApprover = 1
	}
	profileLocked := 0
	if r.FormValue("profile_locked") == "1" {
		profileLocked = 1
	}
	isActive := 0
	if r.FormValue("is_active") == "1" {
		isActive = 1
	}
	resetPass := r.FormValue("reset_password")

	if empNo == "" || email == "" || !strings.Contains(email, "@") || fullName == "" || position == "" {
		a.setFlashError(w, "Employee Number, valid Email, Name, and Position are required.")
		http.Redirect(w, r, "/admin?tab=users", http.StatusSeeOther)
		return
	}

	_, err = a.DB.Exec(`
		UPDATE users SET employee_no = ?, email = ?, full_name = ?, position = ?, role = ?, is_approver = ?, profile_locked = ?, is_active = ?
		WHERE id = ?
	`, empNo, email, fullName, position, role, isApprover, profileLocked, isActive, userID)
	if err != nil {
		a.setFlashError(w, "Failed to update user (Employee Number or Email may already be used by another account).")
		http.Redirect(w, r, "/admin?tab=users", http.StatusSeeOther)
		return
	}

	if resetPass != "" && len(resetPass) >= 6 {
		if hash, err := auth.HashPassword(resetPass); err == nil {
			_, _ = a.DB.Exec(`UPDATE users SET password_hash = ? WHERE id = ?`, hash, userID)
		}
	}

	_, _ = a.DB.Exec(`INSERT INTO audit_logs (user_id, user_name, action, details, ip_address) VALUES (?, ?, 'USER_UPDATED', ?, ?)`,
		admin.ID, admin.FullName, "Updated user "+fullName+" ("+position+")", auth.ClientIP(r))

	a.setFlashSuccess(w, "User "+fullName+" updated.")
	http.Redirect(w, r, "/admin?tab=users", http.StatusSeeOther)
}

// HandleAdminToggleProfileLock gives System Admin 1-click Unlock / Lock control over any user's Profile & E-Signature.
func (a *App) HandleAdminToggleProfileLock(w http.ResponseWriter, r *http.Request) {
	admin := auth.CurrentUser(r)
	userID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	action := strings.ToLower(strings.TrimSpace(r.FormValue("action")))
	redir := strings.TrimSpace(r.FormValue("redirect"))
	if redir == "" || !strings.HasPrefix(redir, "/") {
		redir = "/admin?tab=users"
	}

	var targetName string
	if err := a.DB.QueryRow(`SELECT full_name FROM users WHERE id = ?`, userID).Scan(&targetName); err != nil {
		a.setFlashError(w, "User not found.")
		http.Redirect(w, r, redir, http.StatusSeeOther)
		return
	}
	targetName = models.FormatProperName(targetName)

	if action == "lock" {
		if _, err := a.DB.Exec(`UPDATE users SET profile_locked = 1 WHERE id = ?`, userID); err != nil {
			a.setFlashError(w, "Failed to lock user profile.")
			http.Redirect(w, r, redir, http.StatusSeeOther)
			return
		}
		_, _ = a.DB.Exec(`INSERT INTO audit_logs (user_id, user_name, action, details, ip_address) VALUES (?, ?, 'PROFILE_LOCKED_BY_ADMIN', ?, ?)`,
			admin.ID, admin.FullName, "Locked profile & E-Sign for "+targetName, auth.ClientIP(r))
		a.setFlashSuccess(w, targetName+"'s profile and E-Signature are now locked.")
	} else {
		if _, err := a.DB.Exec(`UPDATE users SET profile_locked = 0 WHERE id = ?`, userID); err != nil {
			a.setFlashError(w, "Failed to unlock user profile.")
			http.Redirect(w, r, redir, http.StatusSeeOther)
			return
		}
		_, _ = a.DB.Exec(`INSERT INTO audit_logs (user_id, user_name, action, details, ip_address) VALUES (?, ?, 'PROFILE_UNLOCKED_BY_ADMIN', ?, ?)`,
			admin.ID, admin.FullName, "Unlocked profile & E-Sign for "+targetName, auth.ClientIP(r))
		_, _ = a.DB.Exec(`
			INSERT INTO notifications (user_id, sop_id, title, message, kind, is_read, created_at)
			VALUES (?, NULL, 'Profile Unlocked for Editing', ?, 'info', 0, ?)
		`, userID, "System Admin ("+admin.FullName+") has unlocked your Profile & E-Signature. Go to Profile & E-Sign to update your details and save again.", time.Now())
		a.setFlashSuccess(w, targetName+"'s profile has been unlocked! They can now edit their Employee No., Name, Position, Email, and E-Signature.")
	}

	http.Redirect(w, r, redir, http.StatusSeeOther)
}

func (a *App) listAnnouncements(activeOnly bool) []models.Announcement {
	q := `SELECT id, message, style, speed, is_active, created_by, created_by_name, created_at, updated_at FROM announcements`
	if activeOnly {
		q += ` WHERE is_active = 1`
	}
	q += ` ORDER BY updated_at DESC, id DESC`
	rows, err := a.DB.Query(q)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var out []models.Announcement
	for rows.Next() {
		var an models.Announcement
		var active int
		if err := rows.Scan(&an.ID, &an.Message, &an.Style, &an.Speed, &active, &an.CreatedBy, &an.CreatedByName, &an.CreatedAt, &an.UpdatedAt); err == nil {
			an.IsActive = active == 1
			an.Style = models.NormalizeAnnouncementStyle(an.Style)
			an.Speed = models.NormalizeAnnouncementSpeed(an.Speed)
			an.CreatedByName = models.FormatProperName(an.CreatedByName)
			out = append(out, an)
		}
	}
	return out
}

func (a *App) HandleAdminCreateAnnouncement(w http.ResponseWriter, r *http.Request) {
	admin := auth.CurrentUser(r)
	_ = r.ParseForm()
	msg := strings.TrimSpace(r.FormValue("message"))
	style := models.NormalizeAnnouncementStyle(r.FormValue("style"))
	speed := models.NormalizeAnnouncementSpeed(r.FormValue("speed"))

	if msg == "" {
		a.setFlashError(w, "Please enter an announcement message.")
		http.Redirect(w, r, "/admin?tab=announcements", http.StatusSeeOther)
		return
	}
	if len(msg) > 500 {
		msg = msg[:500]
	}

	now := time.Now()
	_, err := a.DB.Exec(`
		INSERT INTO announcements (message, style, speed, is_active, created_by, created_by_name, created_at, updated_at)
		VALUES (?, ?, ?, 1, ?, ?, ?, ?)
	`, msg, style, speed, admin.ID, admin.FullName, now, now)
	if err != nil {
		a.setFlashError(w, "Failed to publish marquee announcement.")
		http.Redirect(w, r, "/admin?tab=announcements", http.StatusSeeOther)
		return
	}

	_, _ = a.DB.Exec(`INSERT INTO audit_logs (user_id, user_name, action, details, ip_address) VALUES (?, ?, 'ANNOUNCEMENT_CREATED', ?, ?)`,
		admin.ID, admin.FullName, "Published marquee announcement: "+msg, auth.ClientIP(r))

	a.setFlashSuccess(w, "Marquee announcement published live to all users!")
	http.Redirect(w, r, "/admin?tab=announcements", http.StatusSeeOther)
}

func (a *App) HandleAdminToggleAnnouncement(w http.ResponseWriter, r *http.Request) {
	admin := auth.CurrentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var curr int
	if err := a.DB.QueryRow(`SELECT is_active FROM announcements WHERE id = ?`, id).Scan(&curr); err != nil {
		a.setFlashError(w, "Announcement not found.")
		http.Redirect(w, r, "/admin?tab=announcements", http.StatusSeeOther)
		return
	}
	next := 1
	label := "live on marquee"
	if curr == 1 {
		next = 0
		label = "paused/hidden"
	}
	_, _ = a.DB.Exec(`UPDATE announcements SET is_active = ?, updated_at = ? WHERE id = ?`, next, time.Now(), id)
	_, _ = a.DB.Exec(`INSERT INTO audit_logs (user_id, user_name, action, details, ip_address) VALUES (?, ?, 'ANNOUNCEMENT_TOGGLED', ?, ?)`,
		admin.ID, admin.FullName, "Set announcement #"+strconv.FormatInt(id, 10)+" to "+label, auth.ClientIP(r))

	a.setFlashSuccess(w, "Announcement is now "+label+".")
	http.Redirect(w, r, "/admin?tab=announcements", http.StatusSeeOther)
}

func (a *App) HandleAdminDeleteAnnouncement(w http.ResponseWriter, r *http.Request) {
	admin := auth.CurrentUser(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_, _ = a.DB.Exec(`DELETE FROM announcements WHERE id = ?`, id)
	_, _ = a.DB.Exec(`INSERT INTO audit_logs (user_id, user_name, action, details, ip_address) VALUES (?, ?, 'ANNOUNCEMENT_DELETED', ?, ?)`,
		admin.ID, admin.FullName, "Deleted marquee announcement #"+strconv.FormatInt(id, 10), auth.ClientIP(r))

	a.setFlashSuccess(w, "Announcement deleted.")
	http.Redirect(w, r, "/admin?tab=announcements", http.StatusSeeOther)
}

func (a *App) listAuditLogs(limit int) []models.AuditLog {
	rows, err := a.DB.Query(`
		SELECT id, user_id, user_name, sop_id, sop_doc_no, action, details, ip_address, created_at
		FROM audit_logs
		ORDER BY created_at DESC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var out []models.AuditLog
	for rows.Next() {
		var l models.AuditLog
		var uid, sid sql.NullInt64
		if err := rows.Scan(&l.ID, &uid, &l.UserName, &sid, &l.SOPDocNo, &l.Action, &l.Details, &l.IPAddress, &l.CreatedAt); err == nil {
			if uid.Valid {
				v := uid.Int64
				l.UserID = &v
			}
			if sid.Valid {
				v := sid.Int64
				l.SOPID = &v
			}
			out = append(out, l)
		}
	}
	return out
}
