package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"nkb-sop-system/internal/auth"
	"nkb-sop-system/internal/config"
	"nkb-sop-system/internal/db"
	"nkb-sop-system/internal/handlers"
	"nkb-sop-system/internal/pdfengine"
	"nkb-sop-system/internal/signature"
	"nkb-sop-system/internal/workflow"
	"nkb-sop-system/web"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	conn, err := db.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer conn.Close()

	logoPNG, err := web.Assets.ReadFile("static/img/nkb-logo.png")
	if err != nil {
		log.Fatalf("read embedded NKB logo: %v", err)
	}

	// Ensure all existing signature PNGs are converted to Official Blue Ink
	convertedSigs := signature.NormalizeDirToBlueInk(cfg.SignDir)

	authSvc := auth.NewService(conn, cfg.SecureCookie)
	pdfRenderer := pdfengine.NewRenderer(cfg.BrowserPath, cfg.SignDir, logoPNG)
	wfSvc := workflow.NewService(conn, pdfRenderer, cfg.UploadDir, cfg.PDFDir)

	// Re-render any existing generated SOP/WIP PDFs once so previously rendered PDFs show Official Blue Ink too
	blueMarker := filepath.Join(cfg.PDFDir, ".blue_ink_pdfs_v1")
	if convertedSigs > 0 {
		_ = os.Remove(blueMarker)
	}
	if _, err := os.Stat(blueMarker); os.IsNotExist(err) {
		go func() {
			n := wfSvc.RegenerateAllGeneratedPDFs()
			_ = os.WriteFile(blueMarker, []byte("ok"), 0o644)
			if n > 0 {
				log.Printf("Re-rendered %d existing SOP/WIP PDF(s) with Official Blue Ink signatures", n)
			}
		}()
	}

	app, err := handlers.NewApp(conn, cfg, authSvc, wfSvc, logoPNG)
	if err != nil {
		log.Fatalf("init web app: %v", err)
	}

	mux := http.NewServeMux()

	// Static assets & favicon
	mux.Handle("GET /static/", app.StaticHandler())
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(logoPNG)
	})

	// Auth & Invite-Only Registration routes
	mux.HandleFunc("GET /login", app.HandleLoginPage)
	mux.HandleFunc("POST /login", app.HandleLoginSubmit)
	mux.HandleFunc("POST /logout", app.HandleLogout)
	mux.HandleFunc("GET /register/{token}", app.HandleRegisterPage)
	mux.HandleFunc("POST /register/{token}", app.HandleRegisterSubmit)

	// Protected routes
	mux.HandleFunc("GET /", authSvc.RequireAuth(app.HandleDashboard))
	mux.HandleFunc("GET /notifications", authSvc.RequireAuth(app.HandleNotifications))
	mux.HandleFunc("POST /notifications/read-all", authSvc.RequireAuth(app.HandleMarkAllNotifsRead))

	// Profile & E-Signature
	mux.HandleFunc("GET /profile", authSvc.RequireAuth(app.HandleProfilePage))
	mux.HandleFunc("POST /profile/save", authSvc.RequireAuth(app.HandleProfileSaveAndLock))
	mux.HandleFunc("POST /profile/security", authSvc.RequireAuth(app.HandleProfileUpdateSecurity))
	mux.HandleFunc("POST /profile/avatar", authSvc.RequireAuth(app.HandleProfileAvatarUpload))
	mux.HandleFunc("POST /profile/theme", authSvc.RequireAuth(app.HandleProfileUpdateTheme))
	mux.HandleFunc("POST /profile/info", authSvc.RequireAuth(app.HandleProfileUpdateInfo))
	mux.HandleFunc("POST /profile/signature/draw", authSvc.RequireAuth(app.HandleProfileSignatureDraw))
	mux.HandleFunc("POST /profile/signature/upload", authSvc.RequireAuth(app.HandleProfileSignatureUpload))
	mux.HandleFunc("GET /signatures/{filename}", authSvc.RequireAuth(app.HandleServeSignature))
	mux.HandleFunc("GET /avatars/{filename}", authSvc.RequireAuth(app.HandleServeAvatar))

	// Official NKB Word Templates (SOP & WIP) & Document Lifecycle
	mux.HandleFunc("GET /template/download", authSvc.RequireAuth(app.HandleDownloadOfficialTemplate))
	mux.HandleFunc("GET /template/download-wip", authSvc.RequireAuth(app.HandleDownloadOfficialWIPTemplate))
	mux.HandleFunc("GET /sops", authSvc.RequireAuth(app.HandleSOPList))
	mux.HandleFunc("GET /sops/upload", authSvc.RequireAuth(app.HandleSOPUploadPage))
	mux.HandleFunc("POST /sops/upload", authSvc.RequireAuth(app.HandleSOPUploadSubmit))
	mux.HandleFunc("GET /sops/upload-previous", authSvc.RequireAuth(app.HandleSOPUploadPreviousPage))
	mux.HandleFunc("POST /sops/upload-previous", authSvc.RequireAuth(app.HandleSOPUploadPreviousSubmit))
	mux.HandleFunc("GET /sops/{id}", authSvc.RequireAuth(app.HandleSOPDetail))
	mux.HandleFunc("GET /sops/{id}/pdf", authSvc.RequireAuth(app.HandleSOPViewPDF))
	mux.HandleFunc("GET /sops/{id}/download-docx", authSvc.RequireAuth(app.HandleSOPDownloadDocx))
	mux.HandleFunc("POST /sops/{id}/approve", authSvc.RequireAuth(app.HandleSOPApprove))
	mux.HandleFunc("POST /sops/{id}/return", authSvc.RequireAuth(app.HandleSOPReturn))
	mux.HandleFunc("POST /sops/{id}/resubmit", authSvc.RequireAuth(app.HandleSOPResubmit))
	mux.HandleFunc("GET /sops/{id}/revise", authSvc.RequireAuth(app.HandleSOPRevisePage))
	mux.HandleFunc("POST /sops/{id}/revise", authSvc.RequireAuth(app.HandleSOPReviseSubmit))
	mux.HandleFunc("POST /sops/{id}/recipients", authSvc.RequireAuth(app.HandleSOPAddRecipients))
	mux.HandleFunc("POST /sops/{id}/sign-layout", authSvc.RequireAuth(app.HandleSOPUpdateSignLayout))
	mux.HandleFunc("POST /sops/{id}/acknowledge", authSvc.RequireAuth(app.HandleSOPAcknowledge))

	// Form & Attachments
	mux.HandleFunc("GET /forms", authSvc.RequireAuth(app.HandleFormsPage))
	mux.HandleFunc("POST /forms/upload", authSvc.RequireAuth(app.HandleFormsUpload))
	mux.HandleFunc("GET /forms/{id}/file", authSvc.RequireAuth(app.HandleFormsFile))
	mux.HandleFunc("POST /forms/{id}/delete", authSvc.RequireAuth(app.HandleFormsDelete))

	// Admin routes
	mux.HandleFunc("GET /admin", authSvc.RequireAdmin(app.HandleAdminPage))
	mux.HandleFunc("POST /admin/invites", authSvc.RequireAdmin(app.HandleAdminCreateInvite))
	mux.HandleFunc("POST /admin/invites/{id}/revoke", authSvc.RequireAdmin(app.HandleAdminRevokeInvite))
	mux.HandleFunc("POST /admin/users", authSvc.RequireAdmin(app.HandleAdminCreateUser))
	mux.HandleFunc("POST /admin/users/{id}/update", authSvc.RequireAdmin(app.HandleAdminUpdateUser))
	mux.HandleFunc("POST /admin/users/{id}/toggle-lock", authSvc.RequireAdmin(app.HandleAdminToggleProfileLock))
	mux.HandleFunc("POST /admin/announcements", authSvc.RequireAdmin(app.HandleAdminCreateAnnouncement))
	mux.HandleFunc("POST /admin/announcements/{id}/toggle", authSvc.RequireAdmin(app.HandleAdminToggleAnnouncement))
	mux.HandleFunc("POST /admin/announcements/{id}/delete", authSvc.RequireAdmin(app.HandleAdminDeleteAnnouncement))
	mux.HandleFunc("POST /admin/departments", authSvc.RequireAdmin(app.HandleAdminCreateDepartment))

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           loggingMiddleware(mux),
		ReadHeaderTimeout: 15 * time.Second,
	}

	go func() {
		printStartupBanner(cfg.Addr, cfg.BrowserPath)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server failed: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	log.Println("Shutting down NKB SOP Server...")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s (%s)", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
	})
}

func printStartupBanner(addr, browserPath string) {
	port := addr
	if len(port) > 0 && port[0] == ':' {
		port = port[1:]
	}
	fmt.Println("==================================================================")
	fmt.Println("  NKB MANUFACTURING CORPORATION — SOP & E-SIGNATURE SYSTEM (Go)")
	fmt.Println("==================================================================")
	fmt.Printf("  Local URL  : http://localhost:%s\n", port)
	if ip := detectLANIP(); ip != "" {
		fmt.Printf("  Phone/LAN  : http://%s:%s\n", ip, port)
	}
	fmt.Printf("  PDF Engine : %s\n", browserPath)
	fmt.Println("  Admin Login: admin@nkb.local / NKB@2026")
	fmt.Println("==================================================================")
}

func detectLANIP() string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	for _, a := range addrs {
		if ipnet, ok := a.(*net.IPNet); ok && !ipnet.IP.IsLoopback() {
			if v4 := ipnet.IP.To4(); v4 != nil {
				return v4.String()
			}
		}
	}
	return ""
}
