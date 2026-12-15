package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"nkb-sop-system/internal/auth"
	"nkb-sop-system/internal/models"
	"nkb-sop-system/internal/signature"
)

func (a *App) HandleProfilePage(w http.ResponseWriter, r *http.Request) {
	a.render(w, r, "profile.html", PageData{
		Title:     "My Profile & E-Signature",
		ActiveNav: "profile",
		Data: map[string]any{
			"NowDate": time.Now().Format("Jan 02, 2006 03:04 PM"),
		},
	})
}

// HandleProfileSaveAndLock atomically saves Employee No., Full Name, Position, and E-Signature
// (drawn or uploaded) and permanently locks the profile from further self-editing.
func (a *App) HandleProfileSaveAndLock(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	if u.ProfileLocked {
		a.setFlashError(w, "Your profile and E-Signature are permanently locked. Please contact System Admin if a correction is needed.")
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}

	if err := r.ParseMultipartForm(10 << 20); err != nil {
		a.setFlashError(w, "Upload too large (maximum 8 MB).")
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}

	empNo := strings.ToUpper(strings.TrimSpace(r.FormValue("employee_no")))
	fullName := models.FormatProperName(r.FormValue("full_name"))
	position := models.FormatProperPosition(r.FormValue("position"))
	email := strings.ToLower(strings.TrimSpace(r.FormValue("email")))
	newPass := r.FormValue("new_password")
	signingPIN := strings.TrimSpace(r.FormValue("signing_pin"))

	if empNo == "" || fullName == "" || position == "" || email == "" || !strings.Contains(email, "@") {
		a.setFlashError(w, "Employee Number, Full Name, Position, and a valid Email address are all required.")
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}

	// Ensure Employee Number is not already used by another account
	var conflictCount int
	if err := a.DB.QueryRow(`SELECT COUNT(*) FROM users WHERE UPPER(employee_no) = UPPER(?) AND id != ?`, empNo, u.ID).Scan(&conflictCount); err == nil && conflictCount > 0 {
		a.setFlashError(w, fmt.Sprintf("Employee Number '%s' is already assigned to another user.", empNo))
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}

	// Ensure Email is not already used by another account
	var emailConflict int
	if err := a.DB.QueryRow(`SELECT COUNT(*) FROM users WHERE LOWER(email) = LOWER(?) AND id != ?`, email, u.ID).Scan(&emailConflict); err == nil && emailConflict > 0 {
		a.setFlashError(w, fmt.Sprintf("Email '%s' is already registered to another user.", email))
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}

	// Resolve E-Signature: prefer uploaded file, then drawn canvas, else existing saved signature
	sigPath := u.SignaturePath
	sigMethod := "existing"

	if file, hdr, err := r.FormFile("signature_file"); err == nil && hdr != nil && hdr.Size > 0 {
		defer file.Close()
		fn, err := signature.ProcessUploadedImage(file, a.Cfg.SignDir, u.ID)
		if err != nil {
			a.setFlashError(w, "Could not process uploaded E-Signature image: "+err.Error())
			http.Redirect(w, r, "/profile", http.StatusSeeOther)
			return
		}
		sigPath = fn
		sigMethod = "uploaded image"
	} else if dataURL := strings.TrimSpace(r.FormValue("signature_data")); dataURL != "" {
		fn, err := signature.ProcessCanvasDataURL(dataURL, a.Cfg.SignDir, u.ID)
		if err != nil {
			a.setFlashError(w, "Could not save drawn E-Signature: "+err.Error())
			http.Redirect(w, r, "/profile", http.StatusSeeOther)
			return
		}
		sigPath = fn
		sigMethod = "drawn canvas"
	}

	if sigPath == "" {
		a.setFlashError(w, "Please draw or upload your official E-Signature before saving and locking your profile.")
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}

	if newPass != "" && len(newPass) < 6 {
		a.setFlashError(w, "Password must be at least 6 characters.")
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}
	if signingPIN != "" && (len(signingPIN) < 4 || len(signingPIN) > 8) {
		a.setFlashError(w, "Signing PIN must be 4 to 8 digits/characters.")
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}

	_, err := a.DB.Exec(`
		UPDATE users
		SET employee_no = ?, full_name = ?, position = ?, email = ?, signature_path = ?, profile_locked = 1
		WHERE id = ?
	`, empNo, fullName, position, email, sigPath, u.ID)
	if err != nil {
		a.setFlashError(w, "Failed to save profile: "+err.Error())
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}

	if newPass != "" {
		if hash, err := auth.HashPassword(newPass); err == nil {
			_, _ = a.DB.Exec(`UPDATE users SET password_hash = ? WHERE id = ?`, hash, u.ID)
		}
	}
	if signingPIN != "" {
		if pinHash, err := auth.HashPassword(signingPIN); err == nil {
			_, _ = a.DB.Exec(`UPDATE users SET signing_pin_hash = ? WHERE id = ?`, pinHash, u.ID)
		}
	}

	_, _ = a.DB.Exec(`
		INSERT INTO audit_logs (user_id, user_name, action, details, ip_address)
		VALUES (?, ?, 'PROFILE_LOCKED', ?, ?)
	`, u.ID, fullName, fmt.Sprintf("Saved & locked profile (EmpNo: %s, Email: %s, Name: %s, Position: %s, E-Sign: %s)", empNo, email, fullName, position, sigMethod), auth.ClientIP(r))

	a.setFlashSuccess(w, "Your Employee Number, Full Name, Position, and Email have been saved and locked! (You can still update your E-Signature and Profile Picture anytime.)")
	http.Redirect(w, r, "/profile", http.StatusSeeOther)
}

// HandleProfileUpdateSecurity allows updating Password and Signing PIN even after profile is locked.
func (a *App) HandleProfileUpdateSecurity(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	if err := r.ParseForm(); err != nil {
		a.setFlashError(w, "Invalid form submission.")
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}

	newPass := r.FormValue("new_password")
	signingPIN := strings.TrimSpace(r.FormValue("signing_pin"))
	clearPIN := r.FormValue("clear_pin") == "1"

	updated := false
	if newPass != "" {
		if len(newPass) < 6 {
			a.setFlashError(w, "Password must be at least 6 characters.")
			http.Redirect(w, r, "/profile", http.StatusSeeOther)
			return
		}
		if hash, err := auth.HashPassword(newPass); err == nil {
			_, _ = a.DB.Exec(`UPDATE users SET password_hash = ? WHERE id = ?`, hash, u.ID)
			updated = true
		}
	}

	if clearPIN {
		_, _ = a.DB.Exec(`UPDATE users SET signing_pin_hash = '' WHERE id = ?`, u.ID)
		updated = true
	} else if signingPIN != "" {
		if len(signingPIN) < 4 || len(signingPIN) > 8 {
			a.setFlashError(w, "Signing PIN must be 4 to 8 digits/characters.")
			http.Redirect(w, r, "/profile", http.StatusSeeOther)
			return
		}
		if pinHash, err := auth.HashPassword(signingPIN); err == nil {
			_, _ = a.DB.Exec(`UPDATE users SET signing_pin_hash = ? WHERE id = ?`, pinHash, u.ID)
			updated = true
		}
	}

	if updated {
		a.setFlashSuccess(w, "Account security settings updated.")
	} else {
		a.setFlashError(w, "No security changes were entered.")
	}
	http.Redirect(w, r, "/profile", http.StatusSeeOther)
}

func (a *App) HandleProfileUpdateInfo(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	if u.ProfileLocked {
		a.setFlashError(w, "Your profile is locked and can no longer be edited. Contact System Admin if a correction is needed.")
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}
	a.HandleProfileSaveAndLock(w, r)
}

func (a *App) HandleProfileSignatureDraw(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	if err := r.ParseForm(); err != nil {
		a.setFlashError(w, "Invalid signature data.")
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}
	filename, err := signature.ProcessCanvasDataURL(r.FormValue("signature_data"), a.Cfg.SignDir, u.ID)
	if err != nil {
		a.setFlashError(w, "Could not save drawn E-Signature: "+err.Error())
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}
	// Preserve old signature file on disk so already-signed historical PDFs stay intact.
	_, _ = a.DB.Exec(`UPDATE users SET signature_path = ? WHERE id = ?`, filename, u.ID)
	_, _ = a.DB.Exec(`INSERT INTO audit_logs (user_id, user_name, action, details, ip_address) VALUES (?, ?, 'ESIGN_UPDATED', 'Updated official E-Signature (drawn canvas)', ?)`,
		u.ID, u.FullName, auth.ClientIP(r))
	a.setFlashSuccess(w, "Your Official E-Signature has been updated!")
	http.Redirect(w, r, "/profile", http.StatusSeeOther)
}

func (a *App) HandleProfileSignatureUpload(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		a.setFlashError(w, "File too large (max 8 MB).")
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}
	file, _, err := r.FormFile("signature_file")
	if err != nil {
		a.setFlashError(w, "Please choose a PNG or JPG image of your signature.")
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}
	defer file.Close()
	filename, err := signature.ProcessUploadedImage(file, a.Cfg.SignDir, u.ID)
	if err != nil {
		a.setFlashError(w, "Could not process uploaded signature: "+err.Error())
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}
	// Preserve old signature file on disk so already-signed historical PDFs stay intact.
	_, _ = a.DB.Exec(`UPDATE users SET signature_path = ? WHERE id = ?`, filename, u.ID)
	_, _ = a.DB.Exec(`INSERT INTO audit_logs (user_id, user_name, action, details, ip_address) VALUES (?, ?, 'ESIGN_UPDATED', 'Updated official E-Signature (uploaded image)', ?)`,
		u.ID, u.FullName, auth.ClientIP(r))
	a.setFlashSuccess(w, "Your Official E-Signature has been uploaded and updated!")
	http.Redirect(w, r, "/profile", http.StatusSeeOther)
}

func (a *App) HandleProfileAvatarUpload(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		a.setFlashError(w, "Profile picture too large (maximum 8 MB).")
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}

	file, _, err := r.FormFile("avatar_file")
	if err != nil {
		a.setFlashError(w, "Please choose a PNG or JPG image for your profile picture.")
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}
	defer file.Close()

	filename, err := signature.ProcessAvatarImage(file, a.Cfg.AvatarDir, u.ID)
	if err != nil {
		a.setFlashError(w, "Could not process profile picture: "+err.Error())
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}

	oldAvatar := u.AvatarPath
	if _, err := a.DB.Exec(`UPDATE users SET avatar_path = ? WHERE id = ?`, filename, u.ID); err != nil {
		a.setFlashError(w, "Database error saving profile picture.")
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}
	if oldAvatar != "" && oldAvatar != filename {
		_ = os.Remove(filepath.Join(a.Cfg.AvatarDir, filepath.Base(oldAvatar)))
	}

	_, _ = a.DB.Exec(`INSERT INTO audit_logs (user_id, user_name, action, details, ip_address) VALUES (?, ?, 'AVATAR_UPDATED', 'Updated profile picture', ?)`,
		u.ID, u.FullName, auth.ClientIP(r))

	a.setFlashSuccess(w, "Profile picture updated successfully!")
	http.Redirect(w, r, "/profile", http.StatusSeeOther)
}

func (a *App) HandleServeAvatar(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(r.PathValue("filename"))
	if name == "" || name == "." || strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(a.Cfg.AvatarDir, name)
	if _, err := os.Stat(full); err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=300")
	http.ServeFile(w, r, full)
}

func (a *App) HandleServeSignature(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(r.PathValue("filename"))
	if name == "" || name == "." || strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(a.Cfg.SignDir, name)
	if _, err := os.Stat(full); err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-cache, must-revalidate")
	http.ServeFile(w, r, full)
}

func (a *App) HandleProfileUpdateTheme(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	var rawTheme string
	if strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		var payload struct {
			Theme string `json:"theme"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err == nil {
			rawTheme = payload.Theme
		}
	} else {
		_ = r.ParseForm()
		rawTheme = r.FormValue("theme")
	}

	theme := models.NormalizeTheme(rawTheme)
	if _, err := a.DB.Exec(`UPDATE users SET theme = ? WHERE id = ?`, theme, u.ID); err != nil {
		if strings.Contains(r.Header.Get("Accept"), "application/json") || strings.Contains(r.Header.Get("Content-Type"), "application/json") {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "Failed to save theme"})
			return
		}
		a.setFlashError(w, "Could not save theme preference.")
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}

	if strings.Contains(r.Header.Get("Accept"), "application/json") || strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "theme": theme})
		return
	}
	a.setFlashSuccess(w, "Workspace theme updated!")
	http.Redirect(w, r, "/profile", http.StatusSeeOther)
}
