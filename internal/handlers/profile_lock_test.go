package handlers_test

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nkb-sop-system/internal/auth"
	"nkb-sop-system/internal/config"
	"nkb-sop-system/internal/db"
	"nkb-sop-system/internal/handlers"
	"nkb-sop-system/internal/pdfengine"
	"nkb-sop-system/internal/workflow"
	"nkb-sop-system/web"
)

func makeCanvasDataURL(t *testing.T) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 160, 60))
	for x := 20; x < 140; x++ {
		for dy := -2; dy <= 2; dy++ {
			img.SetNRGBA(x, 30+dy, color.NRGBA{15, 23, 42, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestProfileOneTimeSaveAndLock(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("SOP_DATA_DIR", tmp)

	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.Open(cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	logoPNG, _ := web.Assets.ReadFile("static/img/nkb-logo.png")
	authSvc := auth.NewService(conn, false)
	renderer := pdfengine.NewRenderer(cfg.BrowserPath, cfg.SignDir, logoPNG)
	wfSvc := workflow.NewService(conn, renderer, cfg.UploadDir, cfg.PDFDir)
	app, err := handlers.NewApp(conn, cfg, authSvc, wfSvc, logoPNG)
	if err != nil {
		t.Fatal(err)
	}

	// Verify fresh DB seeds ONLY Admin (zero dummy accounts!)
	var userCount int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&userCount); err != nil || userCount != 1 {
		t.Fatalf("expected exactly 1 seeded user (admin only), got %d", userCount)
	}

	passHash, _ := auth.HashPassword("Test@2026")
	_, err = conn.Exec(`
		INSERT INTO users (employee_no, full_name, email, password_hash, position, department_id, role, is_approver, is_active)
		VALUES ('NKB-TEMP', 'Carlo Mendoza', 'carlo.temp@nkb.local', ?, 'Purchasing Specialist', 1, 'staff', 0, 1)
	`, passHash)
	if err != nil {
		t.Fatal(err)
	}

	user, err := authSvc.GetUserByEmail("carlo.temp@nkb.local")
	if err != nil {
		t.Fatal(err)
	}
	if user.ProfileLocked {
		t.Fatalf("expected new user profile to be unlocked initially")
	}

	// 1. First Save: updates Employee No., Name, Position + saves E-Signature + LOCKS profile!
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("employee_no", "NKB-9901")
	_ = mw.WriteField("email", "carlo.mendoza@nkbmanufacturing.com")
	_ = mw.WriteField("full_name", "Carlo M. Mendoza")
	_ = mw.WriteField("position", "Senior Purchasing Specialist")
	_ = mw.WriteField("signature_data", makeCanvasDataURL(t))
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/profile/save", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req = req.WithContext(auth.WithUser(req.Context(), user))
	rec := httptest.NewRecorder()
	app.HandleProfileSaveAndLock(rec, req)

	updated, err := authSvc.GetUserByID(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !updated.ProfileLocked {
		t.Fatalf("expected profile to be LOCKED after first save")
	}
	if updated.EmployeeNo != "NKB-9901" || updated.Email != "carlo.mendoza@nkbmanufacturing.com" {
		t.Fatalf("expected EmployeeNo NKB-9901 and updated email, got emp=%s email=%s", updated.EmployeeNo, updated.Email)
	}
	if !updated.HasSignature() {
		t.Fatalf("expected E-Signature to be saved together with profile")
	}
	origSig := updated.SignaturePath

	// 2. Second Save Attempt: MUST BE BLOCKED because Profile is Locked!
	var body2 bytes.Buffer
	mw2 := multipart.NewWriter(&body2)
	_ = mw2.WriteField("employee_no", "NKB-HACKED")
	_ = mw2.WriteField("email", "hacked@nkb.local")
	_ = mw2.WriteField("full_name", "Changed Name")
	_ = mw2.WriteField("position", "Changed Pos")
	_ = mw2.WriteField("signature_data", makeCanvasDataURL(t))
	_ = mw2.Close()

	req2 := httptest.NewRequest(http.MethodPost, "/profile/save", &body2)
	req2.Header.Set("Content-Type", mw2.FormDataContentType())
	req2 = req2.WithContext(auth.WithUser(req2.Context(), updated))
	rec2 := httptest.NewRecorder()
	app.HandleProfileSaveAndLock(rec2, req2)

	afterSecond, err := authSvc.GetUserByID(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if afterSecond.EmployeeNo != "NKB-9901" || afterSecond.Email != "carlo.mendoza@nkbmanufacturing.com" || afterSecond.FullName != "Carlo M. Mendoza" || afterSecond.SignaturePath != origSig {
		t.Fatalf("LOCK VIOLATION: locked profile or E-Sign was modified! got emp=%s email=%s name=%s sig=%s",
			afterSecond.EmployeeNo, afterSecond.Email, afterSecond.FullName, afterSecond.SignaturePath)
	}

	// 2b. Updating E-Signature directly via /profile/signature/draw MUST BE ALLOWED even while Profile is Locked!
	drawForm := url.Values{}
	drawForm.Set("signature_data", makeCanvasDataURL(t))
	drawReq := httptest.NewRequest(http.MethodPost, "/profile/signature/draw", strings.NewReader(drawForm.Encode()))
	drawReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	drawReq = drawReq.WithContext(auth.WithUser(drawReq.Context(), afterSecond))
	app.HandleProfileSignatureDraw(httptest.NewRecorder(), drawReq)

	afterSigUpdate, err := authSvc.GetUserByID(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !afterSigUpdate.ProfileLocked || afterSigUpdate.SignaturePath == "" || afterSigUpdate.SignaturePath == origSig {
		t.Fatalf("expected E-Signature to update freely while profile stays locked, orig=%s new=%s locked=%v",
			origSig, afterSigUpdate.SignaturePath, afterSigUpdate.ProfileLocked)
	}

	// 3. System Admin unlocks the user's profile via 1-click toggle-lock -> User CAN edit again!
	admin, err := authSvc.GetUserByEmail("admin@nkb.local")
	if err != nil {
		t.Fatal(err)
	}
	unlockForm := url.Values{}
	unlockForm.Set("action", "unlock")
	unlockReq := httptest.NewRequest(http.MethodPost, "/admin/users/2/toggle-lock", strings.NewReader(unlockForm.Encode()))
	unlockReq.SetPathValue("id", "2")
	unlockReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	unlockReq = unlockReq.WithContext(auth.WithUser(unlockReq.Context(), admin))
	unlockRec := httptest.NewRecorder()
	app.HandleAdminToggleProfileLock(unlockRec, unlockReq)

	unlocked, err := authSvc.GetUserByID(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if unlocked.ProfileLocked {
		t.Fatalf("expected user profile to be UNLOCKED after Admin unlock")
	}

	// User edits & saves again -> succeeds and re-locks!
	var body3 bytes.Buffer
	mw3 := multipart.NewWriter(&body3)
	_ = mw3.WriteField("employee_no", "NKB-9902")
	_ = mw3.WriteField("email", "carlo.updated@nkbmanufacturing.com")
	_ = mw3.WriteField("full_name", "Carlo M. Mendoza")
	_ = mw3.WriteField("position", "Purchasing Manager")
	_ = mw3.Close()

	req3 := httptest.NewRequest(http.MethodPost, "/profile/save", &body3)
	req3.Header.Set("Content-Type", mw3.FormDataContentType())
	req3 = req3.WithContext(auth.WithUser(req3.Context(), unlocked))
	app.HandleProfileSaveAndLock(httptest.NewRecorder(), req3)

	relocked, err := authSvc.GetUserByID(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !relocked.ProfileLocked || relocked.EmployeeNo != "NKB-9902" || relocked.Position != "Purchasing Manager" {
		t.Fatalf("expected unlocked user edit to save and re-lock, got locked=%v emp=%s pos=%s",
			relocked.ProfileLocked, relocked.EmployeeNo, relocked.Position)
	}
}

func TestAdminInviteRegistrationFlow(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("SOP_DATA_DIR", tmp)

	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.Open(cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	logoPNG, _ := web.Assets.ReadFile("static/img/nkb-logo.png")
	authSvc := auth.NewService(conn, false)
	renderer := pdfengine.NewRenderer(cfg.BrowserPath, cfg.SignDir, logoPNG)
	wfSvc := workflow.NewService(conn, renderer, cfg.UploadDir, cfg.PDFDir)
	app, err := handlers.NewApp(conn, cfg, authSvc, wfSvc, logoPNG)
	if err != nil {
		t.Fatal(err)
	}

	admin, err := authSvc.GetUserByEmail("admin@nkb.local")
	if err != nil {
		t.Fatal(err)
	}

	// 1. Admin creates a MULTI-USER (Unlimited) registration invite link
	form := url.Values{}
	form.Set("role", "dept_head")
	form.Set("is_approver", "1")
	form.Set("max_uses", "0")
	form.Set("expiry_hours", "168")

	req := httptest.NewRequest(http.MethodPost, "/admin/invites", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = req.WithContext(auth.WithUser(req.Context(), admin))
	rec := httptest.NewRecorder()
	app.HandleAdminCreateInvite(rec, req)

	var multiToken string
	if err := conn.QueryRow(`SELECT token FROM registration_invites ORDER BY id DESC LIMIT 1`).Scan(&multiToken); err != nil || multiToken == "" {
		t.Fatalf("expected multi-use registration invite token, err=%v", err)
	}

	// 2. First user registers via the multi-use link
	submitReg := func(tok, empNo, fullName, pos, email string) {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		_ = mw.WriteField("employee_no", empNo)
		_ = mw.WriteField("full_name", fullName)
		_ = mw.WriteField("position", pos)
		_ = mw.WriteField("email", email)
		_ = mw.WriteField("password", "StrongPass123")
		_ = mw.WriteField("confirm_password", "StrongPass123")
		_ = mw.WriteField("signature_data", makeCanvasDataURL(t))
		_ = mw.Close()

		r := httptest.NewRequest(http.MethodPost, "/register/"+tok, &body)
		r.SetPathValue("token", tok)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		w := httptest.NewRecorder()
		app.HandleRegisterSubmit(w, r)
	}

	submitReg(multiToken, "NKB-0101", "Maria Santos", "QA Department Head", "qa.head@nkbmanufacturing.com")
	u1, err := authSvc.GetUserByEmail("qa.head@nkbmanufacturing.com")
	if err != nil {
		t.Fatalf("expected first user to register via multi-use link, err=%v", err)
	}
	if !u1.ProfileLocked || !u1.HasSignature() || !u1.IsApprover {
		t.Fatalf("unexpected u1 state: locked=%v sig=%v ap=%v", u1.ProfileLocked, u1.HasSignature(), u1.IsApprover)
	}

	// 3. Second user registers using the EXACT SAME multi-use link -> MUST SUCCEED!
	submitReg(multiToken, "NKB-0102", "Juan Dela Cruz", "Purchasing Department Head", "purchasing.head@nkbmanufacturing.com")
	u2, err := authSvc.GetUserByEmail("purchasing.head@nkbmanufacturing.com")
	if err != nil {
		t.Fatalf("expected second user to register via the same multi-use link, err=%v", err)
	}
	if !u2.ProfileLocked || !u2.HasSignature() {
		t.Fatalf("unexpected u2 state: locked=%v sig=%v", u2.ProfileLocked, u2.HasSignature())
	}

	// 4. One-Time invite link (max_uses = 1) still blocks 2nd user!
	formOne := url.Values{}
	formOne.Set("role", "staff")
	formOne.Set("max_uses", "1")
	formOne.Set("expiry_hours", "24")
	reqOne := httptest.NewRequest(http.MethodPost, "/admin/invites", strings.NewReader(formOne.Encode()))
	reqOne.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqOne = reqOne.WithContext(auth.WithUser(reqOne.Context(), admin))
	app.HandleAdminCreateInvite(httptest.NewRecorder(), reqOne)

	var oneToken string
	_ = conn.QueryRow(`SELECT token FROM registration_invites ORDER BY id DESC LIMIT 1`).Scan(&oneToken)
	submitReg(oneToken, "NKB-0103", "Valid Single User", "QC Analyst", "single@nkbmanufacturing.com")
	submitReg(oneToken, "NKB-0104", "Blocked Second User", "Fake", "blocked@nkbmanufacturing.com")
	if _, err := authSvc.GetUserByEmail("single@nkbmanufacturing.com"); err != nil {
		t.Fatalf("expected single-use invite user to succeed")
	}
	if _, err := authSvc.GetUserByEmail("blocked@nkbmanufacturing.com"); err == nil {
		t.Fatalf("expected 2nd user on max_uses=1 invite to be blocked")
	}
}

func makeAvatarPNGBytes(t *testing.T, w, h int, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestProfileAvatarUpload(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("SOP_DATA_DIR", tmp)

	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.Open(cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	logoPNG, _ := web.Assets.ReadFile("static/img/nkb-logo.png")
	authSvc := auth.NewService(conn, false)
	renderer := pdfengine.NewRenderer(cfg.BrowserPath, cfg.SignDir, logoPNG)
	wfSvc := workflow.NewService(conn, renderer, cfg.UploadDir, cfg.PDFDir)
	app, err := handlers.NewApp(conn, cfg, authSvc, wfSvc, logoPNG)
	if err != nil {
		t.Fatal(err)
	}

	admin, err := authSvc.GetUserByEmail("admin@nkb.local")
	if err != nil {
		t.Fatal(err)
	}

	// 1. Lock admin profile first to prove Profile Picture can still be updated even when locked
	_, _ = conn.Exec(`UPDATE users SET profile_locked = 1 WHERE id = ?`, admin.ID)
	admin, _ = authSvc.GetUserByID(admin.ID)
	if !admin.ProfileLocked {
		t.Fatalf("expected admin profile to be locked for test")
	}

	// 2. Upload rectangular PNG (400x200) -> should crop & resize to 256x256 PNG
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("avatar_file", "portrait.png")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(makeAvatarPNGBytes(t, 400, 200, color.NRGBA{30, 64, 175, 255}))
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/profile/avatar", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req = req.WithContext(auth.WithUser(req.Context(), admin))
	rec := httptest.NewRecorder()
	app.HandleProfileAvatarUpload(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("expected 303 redirect after avatar upload, got %d", rec.Code)
	}

	updated, err := authSvc.GetUserByID(admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !updated.HasAvatar() {
		t.Fatalf("expected user AvatarPath to be set after upload")
	}
	avatarFile := filepath.Join(cfg.AvatarDir, updated.AvatarPath)
	raw, err := os.ReadFile(avatarFile)
	if err != nil {
		t.Fatalf("expected saved avatar file at %s: %v", avatarFile, err)
	}
	decoded, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("expected valid PNG avatar: %v", err)
	}
	if decoded.Bounds().Dx() != 256 || decoded.Bounds().Dy() != 256 {
		t.Fatalf("expected 256x256 avatar, got %dx%d", decoded.Bounds().Dx(), decoded.Bounds().Dy())
	}

	// 3. Serve avatar via GET /avatars/{filename}
	serveReq := httptest.NewRequest(http.MethodGet, "/avatars/"+updated.AvatarPath, nil)
	serveReq.SetPathValue("filename", updated.AvatarPath)
	serveRec := httptest.NewRecorder()
	app.HandleServeAvatar(serveRec, serveReq)
	if serveRec.Code != http.StatusOK {
		t.Fatalf("expected 200 serving avatar, got %d", serveRec.Code)
	}
	if ct := serveRec.Header().Get("Content-Type"); !strings.Contains(ct, "image/png") {
		t.Fatalf("expected image/png content-type, got %q", ct)
	}

	// 4. Update Designer Theme via JSON (allowed even when profile is locked)
	themeReq := httptest.NewRequest(http.MethodPost, "/profile/theme", strings.NewReader(`{"theme":"aurora-glass"}`))
	themeReq.Header.Set("Content-Type", "application/json")
	themeReq.Header.Set("Accept", "application/json")
	themeReq = themeReq.WithContext(auth.WithUser(themeReq.Context(), updated))
	themeRec := httptest.NewRecorder()
	app.HandleProfileUpdateTheme(themeRec, themeReq)
	if themeRec.Code != http.StatusOK {
		t.Fatalf("expected 200 updating theme, got %d", themeRec.Code)
	}
	themed, err := authSvc.GetUserByID(admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	if themed.ThemeOrDefault() != "aurora-glass" {
		t.Fatalf("expected persisted theme aurora-glass, got %q", themed.ThemeOrDefault())
	}

	// Invalid theme falls back safely to executive-gold
	badReq := httptest.NewRequest(http.MethodPost, "/profile/theme", strings.NewReader(`{"theme":"invalid-xyz"}`))
	badReq.Header.Set("Content-Type", "application/json")
	badReq = badReq.WithContext(auth.WithUser(badReq.Context(), themed))
	app.HandleProfileUpdateTheme(httptest.NewRecorder(), badReq)
	fallback, _ := authSvc.GetUserByID(admin.ID)
	if fallback.ThemeOrDefault() != "executive-gold" {
		t.Fatalf("expected fallback theme executive-gold, got %q", fallback.ThemeOrDefault())
	}

	// 5. Admin publishes, toggles, and deletes a Marquee Announcement
	annForm := url.Values{}
	annForm.Set("message", "ISO Audit scheduled this Friday at 9:00 AM")
	annForm.Set("style", "warning")
	annForm.Set("speed", "normal")
	annReq := httptest.NewRequest(http.MethodPost, "/admin/announcements", strings.NewReader(annForm.Encode()))
	annReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	annReq = annReq.WithContext(auth.WithUser(annReq.Context(), admin))
	app.HandleAdminCreateAnnouncement(httptest.NewRecorder(), annReq)

	var annCount int
	_ = conn.QueryRow(`SELECT COUNT(*) FROM announcements WHERE is_active = 1`).Scan(&annCount)
	if annCount != 1 {
		t.Fatalf("expected 1 active marquee announcement, got %d", annCount)
	}

	togReq := httptest.NewRequest(http.MethodPost, "/admin/announcements/1/toggle", nil)
	togReq.SetPathValue("id", "1")
	togReq = togReq.WithContext(auth.WithUser(togReq.Context(), admin))
	app.HandleAdminToggleAnnouncement(httptest.NewRecorder(), togReq)
	_ = conn.QueryRow(`SELECT COUNT(*) FROM announcements WHERE is_active = 1`).Scan(&annCount)
	if annCount != 0 {
		t.Fatalf("expected announcement to be hidden after toggle, got %d active", annCount)
	}

	delReq := httptest.NewRequest(http.MethodPost, "/admin/announcements/1/delete", nil)
	delReq.SetPathValue("id", "1")
	delReq = delReq.WithContext(auth.WithUser(delReq.Context(), admin))
	app.HandleAdminDeleteAnnouncement(httptest.NewRecorder(), delReq)
	_ = conn.QueryRow(`SELECT COUNT(*) FROM announcements`).Scan(&annCount)
	if annCount != 0 {
		t.Fatalf("expected 0 announcements after delete, got %d", annCount)
	}
}
