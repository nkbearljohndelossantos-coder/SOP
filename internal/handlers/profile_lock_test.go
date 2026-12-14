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

	user, err := authSvc.GetUserByEmail("staff.purchasing@nkb.local")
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
