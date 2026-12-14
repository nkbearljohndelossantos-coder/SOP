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

	// 1. Admin creates a one-time registration invite
	form := url.Values{}
	form.Set("email", "qa.head@nkbmanufacturing.com")
	form.Set("position_hint", "QA Department Head")
	form.Set("role", "dept_head")
	form.Set("is_approver", "1")
	form.Set("expiry_hours", "72")

	req := httptest.NewRequest(http.MethodPost, "/admin/invites", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = req.WithContext(auth.WithUser(req.Context(), admin))
	rec := httptest.NewRecorder()
	app.HandleAdminCreateInvite(rec, req)

	var token string
	if err := conn.QueryRow(`SELECT token FROM registration_invites ORDER BY id DESC LIMIT 1`).Scan(&token); err != nil || token == "" {
		t.Fatalf("expected registration invite token to be created, err=%v", err)
	}

	// 2. Invited user completes registration via /register/{token}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("employee_no", "NKB-0101")
	_ = mw.WriteField("full_name", "Maria Santos")
	_ = mw.WriteField("position", "QA Department Head")
	_ = mw.WriteField("email", "qa.head@nkbmanufacturing.com")
	_ = mw.WriteField("password", "StrongPass123")
	_ = mw.WriteField("confirm_password", "StrongPass123")
	_ = mw.WriteField("signature_data", makeCanvasDataURL(t))
	_ = mw.Close()

	regReq := httptest.NewRequest(http.MethodPost, "/register/"+token, &body)
	regReq.SetPathValue("token", token)
	regReq.Header.Set("Content-Type", mw.FormDataContentType())
	regRec := httptest.NewRecorder()
	app.HandleRegisterSubmit(regRec, regReq)

	newUser, err := authSvc.GetUserByEmail("qa.head@nkbmanufacturing.com")
	if err != nil {
		t.Fatalf("expected invited user to be registered, err=%v", err)
	}
	if !newUser.ProfileLocked || !newUser.HasSignature() || !newUser.IsApprover || newUser.EmployeeNo != "NKB-0101" {
		t.Fatalf("unexpected registered user state: locked=%v sig=%v ap=%v emp=%s",
			newUser.ProfileLocked, newUser.HasSignature(), newUser.IsApprover, newUser.EmployeeNo)
	}

	// 3. Reusing the exact same token MUST FAIL (one-time invite!)
	var body2 bytes.Buffer
	mw2 := multipart.NewWriter(&body2)
	_ = mw2.WriteField("employee_no", "NKB-0102")
	_ = mw2.WriteField("full_name", "Impostor User")
	_ = mw2.WriteField("position", "Fake")
	_ = mw2.WriteField("email", "impostor@nkb.local")
	_ = mw2.WriteField("password", "StrongPass123")
	_ = mw2.WriteField("confirm_password", "StrongPass123")
	_ = mw2.WriteField("signature_data", makeCanvasDataURL(t))
	_ = mw2.Close()

	regReq2 := httptest.NewRequest(http.MethodPost, "/register/"+token, &body2)
	regReq2.SetPathValue("token", token)
	regReq2.Header.Set("Content-Type", mw2.FormDataContentType())
	regRec2 := httptest.NewRecorder()
	app.HandleRegisterSubmit(regRec2, regReq2)

	if _, err := authSvc.GetUserByEmail("impostor@nkb.local"); err == nil {
		t.Fatalf("SECURITY VIOLATION: used invite token allowed second registration!")
	}
}
