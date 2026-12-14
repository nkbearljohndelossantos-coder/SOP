package handlers

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"nkb-sop-system/internal/auth"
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

func (a *App) HandleProfileUpdateInfo(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	if err := r.ParseForm(); err != nil {
		a.setFlashError(w, "Invalid form submission.")
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}

	fullName := strings.TrimSpace(r.FormValue("full_name"))
	position := strings.TrimSpace(r.FormValue("position"))
	newPass := r.FormValue("new_password")
	signingPIN := strings.TrimSpace(r.FormValue("signing_pin"))
	clearPIN := r.FormValue("clear_pin") == "1"

	if fullName == "" || position == "" {
		a.setFlashError(w, "Full Name and Position are required.")
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}

	_, err := a.DB.Exec(`UPDATE users SET full_name = ?, position = ? WHERE id = ?`, fullName, position, u.ID)
	if err != nil {
		a.setFlashError(w, "Failed to update profile: "+err.Error())
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}

	if newPass != "" {
		if len(newPass) < 6 {
			a.setFlashError(w, "Password must be at least 6 characters.")
			http.Redirect(w, r, "/profile", http.StatusSeeOther)
			return
		}
		hash, err := auth.HashPassword(newPass)
		if err == nil {
			_, _ = a.DB.Exec(`UPDATE users SET password_hash = ? WHERE id = ?`, hash, u.ID)
		}
	}

	if clearPIN {
		_, _ = a.DB.Exec(`UPDATE users SET signing_pin_hash = '' WHERE id = ?`, u.ID)
	} else if signingPIN != "" {
		if len(signingPIN) < 4 || len(signingPIN) > 8 {
			a.setFlashError(w, "Signing PIN must be 4 to 8 characters/digits.")
			http.Redirect(w, r, "/profile", http.StatusSeeOther)
			return
		}
		pinHash, err := auth.HashPassword(signingPIN)
		if err == nil {
			_, _ = a.DB.Exec(`UPDATE users SET signing_pin_hash = ? WHERE id = ?`, pinHash, u.ID)
		}
	}

	a.setFlashSuccess(w, "Profile information updated successfully.")
	http.Redirect(w, r, "/profile", http.StatusSeeOther)
}

func (a *App) HandleProfileSignatureDraw(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	if err := r.ParseForm(); err != nil {
		a.setFlashError(w, "Invalid signature data.")
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}

	dataURL := r.FormValue("signature_data")
	filename, err := signature.ProcessCanvasDataURL(dataURL, a.Cfg.SignDir, u.ID)
	if err != nil {
		a.setFlashError(w, "Could not save drawn E-Signature: "+err.Error())
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}

	if _, err := a.DB.Exec(`UPDATE users SET signature_path = ? WHERE id = ?`, filename, u.ID); err != nil {
		a.setFlashError(w, "Database error saving E-Signature.")
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}

	_, _ = a.DB.Exec(`INSERT INTO audit_logs (user_id, user_name, action, details, ip_address) VALUES (?, ?, 'ESIGN_UPDATED', 'Updated E-Signature via Draw Pad', ?)`,
		u.ID, u.FullName, auth.ClientIP(r))

	a.setFlashSuccess(w, "Your official E-Signature has been saved and is now recognized by the System!")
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

	if _, err := a.DB.Exec(`UPDATE users SET signature_path = ? WHERE id = ?`, filename, u.ID); err != nil {
		a.setFlashError(w, "Database error saving E-Signature.")
		http.Redirect(w, r, "/profile", http.StatusSeeOther)
		return
	}

	_, _ = a.DB.Exec(`INSERT INTO audit_logs (user_id, user_name, action, details, ip_address) VALUES (?, ?, 'ESIGN_UPDATED', 'Updated E-Signature via Image Upload (auto-cleaned transparent PNG)', ?)`,
		u.ID, u.FullName, auth.ClientIP(r))

	a.setFlashSuccess(w, "Uploaded E-Signature cleaned (transparent background) and saved as your official signature!")
	http.Redirect(w, r, "/profile", http.StatusSeeOther)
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
	w.Header().Set("Cache-Control", "private, max-age=300")
	http.ServeFile(w, r, full)
}
