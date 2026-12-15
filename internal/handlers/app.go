package handlers

import (
	"database/sql"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"nkb-sop-system/internal/auth"
	"nkb-sop-system/internal/config"
	"nkb-sop-system/internal/models"
	"nkb-sop-system/internal/workflow"
	"nkb-sop-system/web"
)

type App struct {
	DB        *sql.DB
	Cfg       *config.Config
	Auth      *auth.Service
	Workflow  *workflow.Service
	LogoPNG   []byte
	Templates map[string]*template.Template
}

func NewApp(db *sql.DB, cfg *config.Config, authSvc *auth.Service, wfSvc *workflow.Service, logoPNG []byte) (*App, error) {
	funcMap := template.FuncMap{
		"formatDateTime": func(t time.Time) string {
			if t.IsZero() {
				return "-"
			}
			return t.Format("Jan 02, 2006 03:04 PM")
		},
		"formatDateTimePtr": func(t *time.Time) string {
			if t == nil || t.IsZero() {
				return "-"
			}
			return t.Format("Jan 02, 2006 03:04 PM")
		},
		"formatDate": func(t time.Time) string {
			if t.IsZero() {
				return "-"
			}
			return t.Format("Jan 02, 2006")
		},
		"initials": func(name string) string {
			parts := strings.Fields(name)
			if len(parts) == 0 {
				return "U"
			}
			if len(parts) == 1 {
				return strings.ToUpper(parts[0][:1])
			}
			return strings.ToUpper(parts[0][:1] + parts[len(parts)-1][:1])
		},
		"add": func(a, b int) int { return a + b },
		"hasID": func(ids []int64, target int64) bool {
			for _, id := range ids {
				if id == target {
					return true
				}
			}
			return false
		},
		"statusClass": func(status string) string {
			switch status {
			case models.SOPStatusApproved:
				return "badge-success"
			case models.SOPStatusReturned:
				return "badge-danger"
			case models.SOPStatusPending, models.ApprovalPending:
				return "badge-warning"
			case models.SOPStatusSuperseded:
				return "badge-muted"
			default:
				return "badge-info"
			}
		},
	}

	pages := []string{
		"login.html",
		"register.html",
		"dashboard.html",
		"sops.html",
		"sop_upload.html",
		"sop_upload_previous.html",
		"sop_revise.html",
		"sop_detail.html",
		"forms.html",
		"profile.html",
		"notifications.html",
		"admin.html",
	}

	tmpls := make(map[string]*template.Template, len(pages))
	for _, p := range pages {
		var t *template.Template
		var err error
		if p == "login.html" || p == "register.html" {
			t, err = template.New(p).Funcs(funcMap).ParseFS(web.Assets, "templates/"+p)
		} else {
			t, err = template.New("base.html").Funcs(funcMap).ParseFS(web.Assets, "templates/base.html", "templates/"+p)
		}
		if err != nil {
			return nil, err
		}
		tmpls[p] = t
	}

	return &App{
		DB:        db,
		Cfg:       cfg,
		Auth:      authSvc,
		Workflow:  wfSvc,
		LogoPNG:   logoPNG,
		Templates: tmpls,
	}, nil
}

func (a *App) StaticHandler() http.Handler {
	sub, err := fs.Sub(web.Assets, "static")
	if err != nil {
		log.Fatalf("embed static sub: %v", err)
	}
	return http.StripPrefix("/static/", http.FileServer(http.FS(sub)))
}

type PageData struct {
	Title           string
	ActiveNav       string
	CompanyName     string
	User            *models.User
	Counts          workflow.DashboardCounts
	MarqueeActive   bool
	MarqueeText     string
	MarqueeStyle    string
	MarqueeDuration string
	FlashSuccess    string
	FlashError      string
	Data            any
}

func (a *App) render(w http.ResponseWriter, r *http.Request, page string, pd PageData) {
	t, ok := a.Templates[page]
	if !ok {
		http.Error(w, "template not found: "+page, http.StatusInternalServerError)
		return
	}
	pd.CompanyName = a.Cfg.CompanyName
	if pd.User == nil {
		pd.User = auth.CurrentUser(r)
	}
	if pd.User != nil {
		pd.Counts = a.Workflow.GetDashboardCounts(pd.User)
		if active := a.listAnnouncements(true); len(active) > 0 {
			msgs := make([]string, 0, len(active))
			for _, item := range active {
				msgs = append(msgs, item.Message)
			}
			pd.MarqueeActive = true
			pd.MarqueeText = strings.Join(msgs, "   •   ")
			pd.MarqueeStyle = models.NormalizeAnnouncementStyle(active[0].Style)
			pd.MarqueeDuration = active[0].DurationCSS()
		}
	}
	if pd.FlashSuccess == "" {
		pd.FlashSuccess = popCookie(w, r, "nkb_flash_ok")
	}
	if pd.FlashError == "" {
		pd.FlashError = popCookie(w, r, "nkb_flash_err")
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	execName := "base.html"
	if page == "login.html" || page == "register.html" {
		execName = page
	}
	if err := t.ExecuteTemplate(w, execName, pd); err != nil {
		log.Printf("render %s error: %v", page, err)
		http.Error(w, "Render error", http.StatusInternalServerError)
	}
}

func (a *App) setFlashSuccess(w http.ResponseWriter, msg string) {
	http.SetCookie(w, &http.Cookie{
		Name:     "nkb_flash_ok",
		Value:    url.QueryEscape(msg),
		Path:     "/",
		MaxAge:   60,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func (a *App) setFlashError(w http.ResponseWriter, msg string) {
	http.SetCookie(w, &http.Cookie{
		Name:     "nkb_flash_err",
		Value:    url.QueryEscape(msg),
		Path:     "/",
		MaxAge:   60,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func popCookie(w http.ResponseWriter, r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil || c.Value == "" {
		return ""
	}
	http.SetCookie(w, &http.Cookie{
		Name:   name,
		Value:  "",
		Path:   "/",
		MaxAge: -1,
	})
	decoded, err := url.QueryUnescape(c.Value)
	if err != nil {
		return c.Value
	}
	return decoded
}

func parseInt64Slice(vals []string) []int64 {
	out := make([]int64, 0, len(vals))
	for _, s := range vals {
		if id, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil && id > 0 {
			out = append(out, id)
		}
	}
	return out
}

func (a *App) ListDepartments() []models.Department {
	rows, err := a.DB.Query(`
		SELECT d.id, d.code, d.name, d.description, d.created_at,
		       (SELECT COUNT(*) FROM users u WHERE u.department_id = d.id AND u.is_active = 1)
		FROM departments d
		ORDER BY d.name ASC
	`)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var out []models.Department
	for rows.Next() {
		var d models.Department
		if err := rows.Scan(&d.ID, &d.Code, &d.Name, &d.Description, &d.CreatedAt, &d.UserCount); err == nil {
			out = append(out, d)
		}
	}
	return out
}

// ListApprovers returns all active Department Heads / Approver users for the Approver Checklist.
func (a *App) ListApprovers() []models.User {
	rows, err := a.DB.Query(`
		SELECT u.id, u.employee_no, u.full_name, u.email, u.position,
		       u.department_id, d.name, d.code, u.role, u.is_approver, u.signature_path, COALESCE(u.avatar_path, ''), u.is_active
		FROM users u
		JOIN departments d ON d.id = u.department_id
		WHERE u.is_active = 1 AND (u.is_approver = 1 OR u.role = 'dept_head')
		ORDER BY d.name ASC, u.full_name ASC
	`)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var out []models.User
	for rows.Next() {
		var u models.User
		var isAp, isAct int
		if err := rows.Scan(&u.ID, &u.EmployeeNo, &u.FullName, &u.Email, &u.Position,
			&u.DepartmentID, &u.DepartmentName, &u.DepartmentCode, &u.Role, &isAp, &u.SignaturePath, &u.AvatarPath, &isAct); err == nil {
			u.FullName = models.FormatProperName(u.FullName)
			u.Position = models.FormatProperPosition(u.Position)
			u.IsApprover = isAp == 1
			u.IsActive = isAct == 1
			out = append(out, u)
		}
	}
	return out
}

func (a *App) ListAllUsers() []models.User {
	rows, err := a.DB.Query(`
		SELECT u.id, u.employee_no, u.full_name, u.email, u.position,
		       u.department_id, d.name, d.code, u.role, u.is_approver, u.signature_path, COALESCE(u.avatar_path, ''), u.profile_locked, u.is_active, u.created_at
		FROM users u
		JOIN departments d ON d.id = u.department_id
		ORDER BY d.name ASC, u.full_name ASC
	`)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var out []models.User
	for rows.Next() {
		var u models.User
		var isAp, profLocked, isAct int
		if err := rows.Scan(&u.ID, &u.EmployeeNo, &u.FullName, &u.Email, &u.Position,
			&u.DepartmentID, &u.DepartmentName, &u.DepartmentCode, &u.Role, &isAp, &u.SignaturePath, &u.AvatarPath, &profLocked, &isAct, &u.CreatedAt); err == nil {
			u.FullName = models.FormatProperName(u.FullName)
			u.Position = models.FormatProperPosition(u.Position)
			u.IsApprover = isAp == 1
			u.ProfileLocked = profLocked == 1
			u.IsActive = isAct == 1
			out = append(out, u)
		}
	}
	return out
}
