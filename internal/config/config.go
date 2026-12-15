package config

import (
	"os"
	"os/exec"
	"path/filepath"
)

type Config struct {
	Addr         string
	DataDir      string
	DBPath       string
	SignDir      string
	AvatarDir    string
	UploadDir    string
	PDFDir       string
	FormsDir     string
	BrowserPath  string
	CompanyName  string
	SecureCookie bool
}

func Load() (*Config, error) {
	addr := os.Getenv("SOP_ADDR")
	if addr == "" {
		addr = ":8090"
	}

	dataDir := os.Getenv("SOP_DATA_DIR")
	if dataDir == "" {
		dataDir = "data"
	}

	absDataDir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}

	cfg := &Config{
		Addr:         addr,
		DataDir:      absDataDir,
		DBPath:       filepath.Join(absDataDir, "sop.db"),
		SignDir:      filepath.Join(absDataDir, "storage", "signatures"),
		AvatarDir:    filepath.Join(absDataDir, "storage", "avatars"),
		UploadDir:    filepath.Join(absDataDir, "storage", "uploads"),
		PDFDir:       filepath.Join(absDataDir, "storage", "pdfs"),
		FormsDir:     filepath.Join(absDataDir, "storage", "forms"),
		BrowserPath:  findHeadlessBrowser(),
		CompanyName:  "NKB MANUFACTURING CORPORATION",
		SecureCookie: os.Getenv("SOP_SECURE_COOKIE") == "true",
	}

	for _, dir := range []string{cfg.DataDir, cfg.SignDir, cfg.AvatarDir, cfg.UploadDir, cfg.PDFDir, cfg.FormsDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}

	return cfg, nil
}

func findHeadlessBrowser() string {
	if env := os.Getenv("SOP_BROWSER_PATH"); env != "" {
		if _, err := os.Stat(env); err == nil {
			return env
		}
	}

	candidates := []string{
		`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}

	for _, name := range []string{"msedge", "chrome", "google-chrome", "chromium", "chromium-browser"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}
