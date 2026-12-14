package handlers

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"nkb-sop-system/internal/auth"
	"nkb-sop-system/internal/models"
	"nkb-sop-system/internal/signature"
)

func (a *App) HandleAdminCreateInvite(w http.ResponseWriter, r *http.Request) {
	admin := auth.CurrentUser(r)
	if err := r.ParseForm(); err != nil {
		a.setFlashError(w, "Invalid form submission.")
		http.Redirect(w, r, "/admin?tab=invites", http.StatusSeeOther)
		return
	}

	email := strings.ToLower(strings.TrimSpace(r.FormValue("email")))
	posHint := models.FormatProperPosition(r.FormValue("position_hint"))
	role := r.FormValue("role")
	if role != models.RoleAdmin && role != models.RoleDeptHead && role != models.RoleStaff {
		role = models.RoleDeptHead
	}
	isApprover := 0
	if r.FormValue("is_approver") == "1" || role == models.RoleDeptHead {
		isApprover = 1
	}

	hours, _ := strconv.Atoi(r.FormValue("expiry_hours"))
	if hours <= 0 || hours > 8760 {
		hours = 168 // default 7 days
	}

	maxUses, err := strconv.Atoi(strings.TrimSpace(r.FormValue("max_uses")))
	if err != nil || maxUses < 0 {
		maxUses = 0 // 0 = Unlimited (Multiple Users)
	}

	if email != "" {
		var exists int
		if err := a.DB.QueryRow(`SELECT COUNT(*) FROM users WHERE LOWER(email) = LOWER(?)`, email).Scan(&exists); err == nil && exists > 0 {
			a.setFlashError(w, fmt.Sprintf("A user with email '%s' is already registered.", email))
			http.Redirect(w, r, "/admin?tab=invites", http.StatusSeeOther)
			return
		}
	}

	buf := make([]byte, 20)
	if _, err := rand.Read(buf); err != nil {
		a.setFlashError(w, "Failed to generate invite token.")
		http.Redirect(w, r, "/admin?tab=invites", http.StatusSeeOther)
		return
	}
	token := hex.EncodeToString(buf)
	now := time.Now()
	expiresAt := now.Add(time.Duration(hours) * time.Hour)

	_, err = a.DB.Exec(`
		INSERT INTO registration_invites (token, email, position_hint, role, is_approver, max_uses, use_count, created_by, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, 0, ?, ?, ?)
	`, token, email, posHint, role, isApprover, maxUses, admin.ID, expiresAt, now)
	if err != nil {
		a.setFlashError(w, "Failed to create registration invite: "+err.Error())
		http.Redirect(w, r, "/admin?tab=invites", http.StatusSeeOther)
		return
	}

	limitStr := "Unlimited"
	if maxUses > 0 {
		limitStr = fmt.Sprintf("Max %d", maxUses)
	}
	details := fmt.Sprintf("Generated registration invite (Role: %s, Approver: %v, Limit: %s)", role, isApprover == 1, limitStr)
	if email != "" {
		details += " for " + email
	}
	_, _ = a.DB.Exec(`INSERT INTO audit_logs (user_id, user_name, action, details, ip_address) VALUES (?, ?, 'INVITE_CREATED', ?, ?)`,
		admin.ID, admin.FullName, details, auth.ClientIP(r))

	a.setFlashSuccess(w, "Registration invite link created! Copy or send the link below to the user.")
	http.Redirect(w, r, "/admin?tab=invites", http.StatusSeeOther)
}

func (a *App) HandleAdminRevokeInvite(w http.ResponseWriter, r *http.Request) {
	admin := auth.CurrentUser(r)
	invID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	_, _ = a.DB.Exec(`DELETE FROM registration_invites WHERE id = ?`, invID)
	_, _ = a.DB.Exec(`INSERT INTO audit_logs (user_id, user_name, action, details, ip_address) VALUES (?, ?, 'INVITE_REVOKED', ?, ?)`,
		admin.ID, admin.FullName, fmt.Sprintf("Revoked invite #%d", invID), auth.ClientIP(r))

	a.setFlashSuccess(w, "Registration invite revoked.")
	http.Redirect(w, r, "/admin?tab=invites", http.StatusSeeOther)
}

func (a *App) HandleRegisterPage(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.PathValue("token"))
	inv, err := a.getInviteByToken(token)
	if err != nil || !inv.IsValid() {
		a.render(w, r, "register.html", PageData{
			Title: "Registration Link Unavailable — NKB SOP System",
			Data: map[string]any{
				"Invalid": true,
			},
		})
		return
	}

	a.render(w, r, "register.html", PageData{
		Title: "Complete Registration — NKB SOP System",
		Data: map[string]any{
			"Invalid": false,
			"Invite":  inv,
		},
	})
}

func (a *App) HandleRegisterSubmit(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.PathValue("token"))
	inv, err := a.getInviteByToken(token)
	if err != nil || !inv.IsValid() {
		a.setFlashError(w, "This registration link is invalid, expired, or has already been used.")
		http.Redirect(w, r, "/register/"+token, http.StatusSeeOther)
		return
	}

	if err := r.ParseMultipartForm(10 << 20); err != nil {
		a.setFlashError(w, "Upload too large (maximum 8 MB).")
		http.Redirect(w, r, "/register/"+token, http.StatusSeeOther)
		return
	}

	empNo := strings.ToUpper(strings.TrimSpace(r.FormValue("employee_no")))
	fullName := models.FormatProperName(r.FormValue("full_name"))
	position := models.FormatProperPosition(r.FormValue("position"))
	email := strings.ToLower(strings.TrimSpace(r.FormValue("email")))
	password := r.FormValue("password")
	confirmPass := r.FormValue("confirm_password")
	signingPIN := strings.TrimSpace(r.FormValue("signing_pin"))

	if empNo == "" || fullName == "" || position == "" || email == "" || !strings.Contains(email, "@") {
		a.setFlashError(w, "Employee Number, Full Name, Position, and a valid Email address are required.")
		http.Redirect(w, r, "/register/"+token, http.StatusSeeOther)
		return
	}
	if len(password) < 6 {
		a.setFlashError(w, "Password must be at least 6 characters.")
		http.Redirect(w, r, "/register/"+token, http.StatusSeeOther)
		return
	}
	if password != confirmPass {
		a.setFlashError(w, "Password and Confirm Password do not match.")
		http.Redirect(w, r, "/register/"+token, http.StatusSeeOther)
		return
	}
	if signingPIN != "" && (len(signingPIN) < 4 || len(signingPIN) > 8) {
		a.setFlashError(w, "Optional Signing PIN must be 4 to 8 digits/characters.")
		http.Redirect(w, r, "/register/"+token, http.StatusSeeOther)
		return
	}

	var empConflict, emailConflict int
	_ = a.DB.QueryRow(`SELECT COUNT(*) FROM users WHERE UPPER(employee_no) = UPPER(?)`, empNo).Scan(&empConflict)
	if empConflict > 0 {
		a.setFlashError(w, fmt.Sprintf("Employee Number '%s' is already registered.", empNo))
		http.Redirect(w, r, "/register/"+token, http.StatusSeeOther)
		return
	}
	_ = a.DB.QueryRow(`SELECT COUNT(*) FROM users WHERE LOWER(email) = LOWER(?)`, email).Scan(&emailConflict)
	if emailConflict > 0 {
		a.setFlashError(w, fmt.Sprintf("Email '%s' is already registered.", email))
		http.Redirect(w, r, "/register/"+token, http.StatusSeeOther)
		return
	}

	// Process E-Signature (upload or drawn canvas)
	tempID := time.Now().UnixNano() % 1000000
	var sigPath string
	if file, hdr, err := r.FormFile("signature_file"); err == nil && hdr != nil && hdr.Size > 0 {
		defer file.Close()
		fn, err := signature.ProcessUploadedImage(file, a.Cfg.SignDir, tempID)
		if err != nil {
			a.setFlashError(w, "Could not process uploaded E-Signature image: "+err.Error())
			http.Redirect(w, r, "/register/"+token, http.StatusSeeOther)
			return
		}
		sigPath = fn
	} else if dataURL := strings.TrimSpace(r.FormValue("signature_data")); dataURL != "" {
		fn, err := signature.ProcessCanvasDataURL(dataURL, a.Cfg.SignDir, tempID)
		if err != nil {
			a.setFlashError(w, "Could not save drawn E-Signature: "+err.Error())
			http.Redirect(w, r, "/register/"+token, http.StatusSeeOther)
			return
		}
		sigPath = fn
	}

	if sigPath == "" {
		a.setFlashError(w, "Please draw or upload your official E-Signature to complete registration.")
		http.Redirect(w, r, "/register/"+token, http.StatusSeeOther)
		return
	}

	passHash, err := auth.HashPassword(password)
	if err != nil {
		a.setFlashError(w, "Failed to secure password.")
		http.Redirect(w, r, "/register/"+token, http.StatusSeeOther)
		return
	}
	pinHash := ""
	if signingPIN != "" {
		if h, err := auth.HashPassword(signingPIN); err == nil {
			pinHash = h
		}
	}

	var defaultDeptID int64
	_ = a.DB.QueryRow(`SELECT id FROM departments ORDER BY id ASC LIMIT 1`).Scan(&defaultDeptID)
	if defaultDeptID == 0 {
		defaultDeptID = 1
	}

	isAp := 0
	if inv.IsApprover || inv.Role == models.RoleDeptHead {
		isAp = 1
	}

	now := time.Now()
	tx, err := a.DB.Begin()
	if err != nil {
		a.setFlashError(w, "Registration failed — please try again.")
		http.Redirect(w, r, "/register/"+token, http.StatusSeeOther)
		return
	}
	defer tx.Rollback()

	// Atomically verify invite is still within its usage limit
	var curMax, curUses int
	if err := tx.QueryRow(`SELECT max_uses, use_count FROM registration_invites WHERE id = ?`, inv.ID).Scan(&curMax, &curUses); err != nil {
		a.setFlashError(w, "This registration link is no longer valid.")
		http.Redirect(w, r, "/register/"+token, http.StatusSeeOther)
		return
	}
	if curMax > 0 && curUses >= curMax {
		a.setFlashError(w, "This registration link has reached its maximum number of registrations.")
		http.Redirect(w, r, "/register/"+token, http.StatusSeeOther)
		return
	}

	res, err := tx.Exec(`
		INSERT INTO users (employee_no, full_name, email, password_hash, position, department_id, role, is_approver, signature_path, signing_pin_hash, profile_locked, is_active, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, 1, ?)
	`, empNo, fullName, email, passHash, position, defaultDeptID, inv.Role, isAp, sigPath, pinHash, now)
	if err != nil {
		a.setFlashError(w, "Could not complete registration (Employee Number or Email may already exist).")
		http.Redirect(w, r, "/register/"+token, http.StatusSeeOther)
		return
	}
	newUserID, _ := res.LastInsertId()

	if _, err := tx.Exec(`
		UPDATE registration_invites
		SET use_count = use_count + 1,
		    used_at = ?,
		    used_by_user_id = ?
		WHERE id = ?
	`, now, newUserID, inv.ID); err != nil {
		a.setFlashError(w, "Could not update registration invite usage.")
		http.Redirect(w, r, "/register/"+token, http.StatusSeeOther)
		return
	}

	if err := tx.Commit(); err != nil {
		a.setFlashError(w, "Registration failed — please try again.")
		http.Redirect(w, r, "/register/"+token, http.StatusSeeOther)
		return
	}

	_, _ = a.DB.Exec(`INSERT INTO audit_logs (user_id, user_name, action, details, ip_address) VALUES (?, ?, 'USER_REGISTERED_VIA_INVITE', ?, ?)`,
		newUserID, fullName, fmt.Sprintf("Registered via invite #%d (EmpNo: %s, Email: %s, Position: %s)", inv.ID, empNo, email, position), auth.ClientIP(r))

	// Auto sign in the newly registered user
	_, _ = a.Auth.CreateSession(w, newUserID)
	a.setFlashSuccess(w, "Welcome to NKB SOP System! Your account, Employee Number, and E-Signature are registered and locked.")
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *App) getInviteByToken(token string) (*models.RegistrationInvite, error) {
	var inv models.RegistrationInvite
	var isAp int
	var usedAt sql.NullTime
	err := a.DB.QueryRow(`
		SELECT i.id, i.token, i.email, i.position_hint, i.role, i.is_approver,
		       i.max_uses, i.use_count,
		       i.created_by, u.full_name, i.expires_at, i.used_at, i.created_at
		FROM registration_invites i
		JOIN users u ON u.id = i.created_by
		WHERE i.token = ?
	`, token).Scan(&inv.ID, &inv.Token, &inv.Email, &inv.PositionHint, &inv.Role, &isAp,
		&inv.MaxUses, &inv.UseCount,
		&inv.CreatedBy, &inv.CreatedByName, &inv.ExpiresAt, &usedAt, &inv.CreatedAt)
	if err != nil {
		return nil, err
	}
	inv.IsApprover = isAp == 1
	if usedAt.Valid {
		t := usedAt.Time
		inv.UsedAt = &t
	}
	return &inv, nil
}

func (a *App) listInvites() []models.RegistrationInvite {
	rows, err := a.DB.Query(`
		SELECT i.id, i.token, i.email, i.position_hint, i.role, i.is_approver,
		       i.max_uses, i.use_count,
		       i.created_by, c.full_name, i.expires_at, i.used_at, COALESCE(u.full_name, ''), i.created_at
		FROM registration_invites i
		JOIN users c ON c.id = i.created_by
		LEFT JOIN users u ON u.id = i.used_by_user_id
		ORDER BY i.created_at DESC
		LIMIT 100
	`)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var out []models.RegistrationInvite
	for rows.Next() {
		var inv models.RegistrationInvite
		var isAp int
		var usedAt sql.NullTime
		if err := rows.Scan(&inv.ID, &inv.Token, &inv.Email, &inv.PositionHint, &inv.Role, &isAp,
			&inv.MaxUses, &inv.UseCount,
			&inv.CreatedBy, &inv.CreatedByName, &inv.ExpiresAt, &usedAt, &inv.UsedByName, &inv.CreatedAt); err == nil {
			inv.IsApprover = isAp == 1
			if usedAt.Valid {
				t := usedAt.Time
				inv.UsedAt = &t
			}
			out = append(out, inv)
		}
	}
	return out
}

func BaseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}
