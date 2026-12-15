package models

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// FormatProperName formats a person's name into clean Title Case (first letter uppercase,
// remaining letters lowercase per word, preserving hyphens, apostrophes, and initials).
// Example: "JUAN A. DELA CRUZ-REYES" -> "Juan A. Dela Cruz-Reyes".
func FormatProperName(raw string) string {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return ""
	}
	for i, w := range fields {
		fields[i] = titleCaseWord(w)
	}
	return strings.Join(fields, " ")
}

var positionAcronyms = map[string]bool{
	"QA": true, "QC": true, "IT": true, "HR": true, "VP": true, "AVP": true, "SVP": true, "EVP": true,
	"CEO": true, "COO": true, "CFO": true, "CTO": true, "GM": true, "AGM": true, "OIC": true,
	"GMP": true, "SOP": true, "ISO": true, "FDA": true, "R&D": true, "MIS": true, "ERP": true,
	"EHS": true, "HSE": true, "OSH": true, "PCO": true, "CPA": true, "RPH": true, "RCH": true,
	"I": true, "II": true, "III": true, "IV": true,
}

// FormatProperPosition formats job titles into clean Title Case while keeping standard
// corporate/technical acronyms (QA, QC, IT, HR, VP, R&D, II, III, etc.) uppercase.
// Example: "QA DEPARTMENT HEAD" -> "QA Department Head", "PRODUCTION MANAGER" -> "Production Manager".
func FormatProperPosition(raw string) string {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return ""
	}
	for i, w := range fields {
		// Handle slash-separated titles like "QA/QC MANAGER"
		if strings.Contains(w, "/") {
			parts := strings.Split(w, "/")
			for j, p := range parts {
				parts[j] = formatPositionToken(p)
			}
			fields[i] = strings.Join(parts, "/")
			continue
		}
		fields[i] = formatPositionToken(w)
	}
	return strings.Join(fields, " ")
}

func formatPositionToken(w string) string {
	trimmed := strings.Trim(w, "(),.")
	upper := strings.ToUpper(trimmed)
	if positionAcronyms[upper] {
		return strings.ToUpper(w)
	}
	return titleCaseWord(w)
}

func titleCaseWord(w string) string {
	var b strings.Builder
	b.Grow(len(w))
	capNext := true
	for _, r := range w {
		if unicode.IsLetter(r) {
			if capNext {
				b.WriteRune(unicode.ToUpper(r))
				capNext = false
			} else {
				b.WriteRune(unicode.ToLower(r))
			}
		} else {
			b.WriteRune(r)
			// Capitalize letter following hyphen, apostrophe, or period (e.g., "Dela-Cruz", "O'Brien", "J.R.")
			if r == '-' || r == '\'' || r == '.' {
				capNext = true
			}
		}
	}
	return b.String()
}

const (
	RoleAdmin    = "admin"
	RoleDeptHead = "dept_head"
	RoleStaff    = "staff"
)

const (
	DocTypeSOP = "SOP"
	DocTypeWIP = "WIP"
)

const (
	SOPStatusPending    = "PENDING_APPROVAL"
	SOPStatusReturned   = "RETURNED"
	SOPStatusApproved   = "APPROVED"
	SOPStatusSuperseded = "SUPERSEDED"
)

const (
	ApprovalPending  = "PENDING"
	ApprovalApproved = "APPROVED"
	ApprovalReturned = "RETURNED"
)

type Department struct {
	ID          int64     `json:"id"`
	Code        string    `json:"code"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
	UserCount   int       `json:"user_count,omitempty"`
}

type User struct {
	ID             int64     `json:"id"`
	EmployeeNo     string    `json:"employee_no"`
	FullName       string    `json:"full_name"`
	Email          string    `json:"email"`
	PasswordHash   string    `json:"-"`
	Position       string    `json:"position"`
	DepartmentID   int64     `json:"department_id"`
	DepartmentName string    `json:"department_name,omitempty"`
	DepartmentCode string    `json:"department_code,omitempty"`
	Role           string    `json:"role"` // admin, dept_head, staff
	IsApprover     bool      `json:"is_approver"`
	SignaturePath  string    `json:"signature_path"`
	AvatarPath     string    `json:"avatar_path"`
	Theme          string    `json:"theme"`
	SigningPINHash string    `json:"-"`
	ProfileLocked  bool      `json:"profile_locked"`
	IsActive       bool      `json:"is_active"`
	CreatedAt      time.Time `json:"created_at"`
}

const DefaultTheme = "executive-gold"

var ValidThemes = map[string]bool{
	"executive-gold":       true,
	"obsidian-midnight":    true,
	"industrial-blueprint": true,
	"emerald-botanical":    true,
	"aurora-glass":         true,
	"sakura-marble":        true,
}

func NormalizeTheme(raw string) string {
	t := strings.ToLower(strings.TrimSpace(raw))
	if ValidThemes[t] {
		return t
	}
	return DefaultTheme
}

func (u *User) ThemeOrDefault() string {
	if u == nil {
		return DefaultTheme
	}
	return NormalizeTheme(u.Theme)
}

func (u *User) HasSignature() bool {
	return u != nil && u.SignaturePath != ""
}

func (u *User) HasAvatar() bool {
	return u != nil && u.AvatarPath != ""
}

func (u *User) HasSigningPIN() bool {
	return u != nil && u.SigningPINHash != ""
}

func (u *User) IsAdmin() bool {
	return u != nil && u.Role == RoleAdmin
}

func (u *User) RoleLabel() string {
	switch u.Role {
	case RoleAdmin:
		return "System Admin"
	case RoleDeptHead:
		return "Department Head"
	default:
		return "Staff"
	}
}

type SOP struct {
	ID                  int64      `json:"id"`
	DocType             string     `json:"doc_type"` // "SOP" or "WIP"
	DocNo               string     `json:"doc_no"`
	RelatedSOP          string     `json:"related_sop"`
	Title               string     `json:"title"`
	RevisionNo          string     `json:"revision_no"`
	Supersedes          string     `json:"supersedes"`
	IssueDate           string     `json:"issue_date"`
	EffectiveDate       string     `json:"effective_date"`
	ReasonOfChanges     string     `json:"reason_of_changes"`
	SourceFileName      string     `json:"source_file_name"`
	SourceFilePath      string     `json:"source_file_path"`
	CurrentPDFPath      string     `json:"current_pdf_path"`
	PDFSHA256           string     `json:"pdf_sha256"`
	OwnerDepartmentID   int64      `json:"owner_department_id"`
	OwnerDepartmentName string     `json:"owner_department_name,omitempty"`
	CreatedBy           int64      `json:"created_by"`
	CreatorName         string     `json:"creator_name,omitempty"`
	CreatorPosition     string     `json:"creator_position,omitempty"`
	CreatorDeptName     string     `json:"creator_dept_name,omitempty"`
	CreatorSignPath     string     `json:"creator_sign_path,omitempty"`
	SubmittedAt         time.Time  `json:"submitted_at"`
	Status              string     `json:"status"`
	IsPrevious          bool       `json:"is_previous"`
	ParentSOPID         *int64     `json:"parent_sop_id,omitempty"`
	SignLayout          string     `json:"sign_layout"`
	ReturnRemarks       string     `json:"return_remarks"`
	ReturnedByName      string     `json:"returned_by_name,omitempty"`
	ApprovedAt          *time.Time `json:"approved_at,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`

	// Hydrated relations
	Approvals       []SOPApproval       `json:"approvals,omitempty"`
	TargetDepts     []Department        `json:"target_depts,omitempty"`
	TargetUsers     []User              `json:"target_users,omitempty"`
	Acknowledgments []SOPAcknowledgment `json:"acknowledgments,omitempty"`
	SignedCount     int                 `json:"signed_count,omitempty"`
	TotalApprovers  int                 `json:"total_approvers,omitempty"`
	IsAcknowledged  bool                `json:"is_acknowledged,omitempty"`
}

const (
	SignLayoutClassicGrid       = "classic-grid"
	SignLayoutExecutiveNavyGold = "executive-navy-gold"
	SignLayoutISOTableRows      = "iso-table-rows"
	SignLayoutMinimalClean      = "minimal-clean"
)

var ValidSignLayouts = map[string]bool{
	SignLayoutClassicGrid:       true,
	SignLayoutExecutiveNavyGold: true,
	SignLayoutISOTableRows:      true,
	SignLayoutMinimalClean:      true,
}

func NormalizeSignLayout(raw string) string {
	v := strings.ToLower(strings.TrimSpace(raw))
	if ValidSignLayouts[v] {
		return v
	}
	return SignLayoutClassicGrid
}

func (s *SOP) SignLayoutOrDefault() string {
	if s == nil {
		return SignLayoutClassicGrid
	}
	return NormalizeSignLayout(s.SignLayout)
}

// NextRevisionNo increments a numeric revision string preserving zero-padding (e.g. "00" -> "01", "09" -> "10").
func NextRevisionNo(curr string) string {
	trimmed := strings.TrimSpace(curr)
	if n, err := strconv.Atoi(trimmed); err == nil && n >= 0 {
		width := len(trimmed)
		if width < 2 {
			width = 2
		}
		return fmt.Sprintf("%0*d", width, n+1)
	}
	return "01"
}

func (s *SOP) IsWIP() bool {
	return s != nil && strings.EqualFold(s.DocType, DocTypeWIP)
}

func (s *SOP) StatusLabel() string {
	switch s.Status {
	case SOPStatusPending:
		return "Pending Approval"
	case SOPStatusReturned:
		return "Returned for Revision"
	case SOPStatusApproved:
		return "Approved"
	case SOPStatusSuperseded:
		return "Superseded"
	default:
		return s.Status
	}
}

type SOPApproval struct {
	ID                     int64      `json:"id"`
	SOPID                  int64      `json:"sop_id"`
	StepOrder              int        `json:"step_order"`
	RoleLabel              string     `json:"role_label"` // e.g., "Approved By" / "Department Head Approval"
	UserID                 int64      `json:"user_id"`
	SignerName             string     `json:"signer_name"`
	SignerPosition         string     `json:"signer_position"`
	SignerDepartment       string     `json:"signer_department"`
	SignaturePathSnapshot  string     `json:"signature_path_snapshot"`
	Status                 string     `json:"status"` // PENDING, APPROVED, RETURNED
	Remarks                string     `json:"remarks"`
	ActedAt                *time.Time `json:"acted_at,omitempty"`
}

type SOPAcknowledgment struct {
	ID             int64     `json:"id"`
	SOPID          int64     `json:"sop_id"`
	UserID         int64     `json:"user_id"`
	UserName       string    `json:"user_name"`
	UserPosition   string    `json:"user_position"`
	DepartmentName string    `json:"department_name"`
	AcknowledgedAt time.Time `json:"acknowledged_at"`
}

type Notification struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	SOPID     *int64    `json:"sop_id,omitempty"`
	Title     string    `json:"title"`
	Message   string    `json:"message"`
	Kind      string    `json:"kind"` // info, success, warning, danger
	IsRead    bool      `json:"is_read"`
	CreatedAt time.Time `json:"created_at"`
}

type AuditLog struct {
	ID        int64     `json:"id"`
	UserID    *int64    `json:"user_id,omitempty"`
	UserName  string    `json:"user_name"`
	SOPID     *int64    `json:"sop_id,omitempty"`
	SOPDocNo  string    `json:"sop_doc_no"`
	Action    string    `json:"action"`
	Details   string    `json:"details"`
	IPAddress string    `json:"ip_address"`
	CreatedAt time.Time `json:"created_at"`
}

type RegistrationInvite struct {
	ID            int64      `json:"id"`
	Token         string     `json:"token"`
	Email         string     `json:"email"`
	PositionHint  string     `json:"position_hint"`
	Role          string     `json:"role"`
	IsApprover    bool       `json:"is_approver"`
	MaxUses       int        `json:"max_uses"` // 0 = unlimited
	UseCount      int        `json:"use_count"`
	CreatedBy     int64      `json:"created_by"`
	CreatedByName string     `json:"created_by_name"`
	ExpiresAt     time.Time  `json:"expires_at"`
	UsedAt        *time.Time `json:"used_at,omitempty"`
	UsedByName    string     `json:"used_by_name,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}

func (inv *RegistrationInvite) StatusLabel() string {
	if time.Now().After(inv.ExpiresAt) {
		return "Expired"
	}
	if inv.MaxUses > 0 && inv.UseCount >= inv.MaxUses {
		return "Limit Reached"
	}
	return "Active"
}

func (inv *RegistrationInvite) IsValid() bool {
	if time.Now().After(inv.ExpiresAt) {
		return false
	}
	if inv.MaxUses > 0 && inv.UseCount >= inv.MaxUses {
		return false
	}
	return true
}

func (inv *RegistrationInvite) UsageLabel() string {
	if inv.MaxUses == 0 {
		if inv.UseCount == 1 {
			return "1 registered (Unlimited)"
		}
		return fmt.Sprintf("%d registered (Unlimited)", inv.UseCount)
	}
	return fmt.Sprintf("%d / %d used", inv.UseCount, inv.MaxUses)
}

type FormAttachment struct {
	ID               int64     `json:"id"`
	FormNo           string    `json:"form_no"`
	Title            string    `json:"title"`
	Category         string    `json:"category"` // "Form" or "Attachment"
	RelatedDocNo     string    `json:"related_doc_no"`
	RevisionNo       string    `json:"revision_no"`
	Description      string    `json:"description"`
	FileName         string    `json:"file_name"`
	FilePath         string    `json:"file_path"`
	FileSize         int64     `json:"file_size"`
	MimeType         string    `json:"mime_type"`
	UploadedBy       int64     `json:"uploaded_by"`
	UploaderName     string    `json:"uploader_name"`
	UploaderPosition string    `json:"uploader_position"`
	IsPublicAll      bool      `json:"is_public_all"`
	CreatedAt        time.Time `json:"created_at"`
	Recipients       []User    `json:"recipients,omitempty"`
}

func (f *FormAttachment) SizeLabel() string {
	const kb = 1024
	const mb = 1024 * kb
	if f.FileSize >= mb {
		return fmt.Sprintf("%.1f MB", float64(f.FileSize)/float64(mb))
	}
	if f.FileSize >= kb {
		return fmt.Sprintf("%.1f KB", float64(f.FileSize)/float64(kb))
	}
	return fmt.Sprintf("%d B", f.FileSize)
}

func (f *FormAttachment) CanPreviewInline() bool {
	ext := strings.ToLower(f.FileName)
	return strings.HasSuffix(ext, ".pdf") || strings.HasSuffix(ext, ".png") || strings.HasSuffix(ext, ".jpg") || strings.HasSuffix(ext, ".jpeg")
}

type Announcement struct {
	ID            int64     `json:"id"`
	Message       string    `json:"message"`
	Style         string    `json:"style"` // gold, info, warning, danger, success
	Speed         string    `json:"speed"` // slow, normal, fast
	IsActive      bool      `json:"is_active"`
	CreatedBy     int64     `json:"created_by"`
	CreatedByName string    `json:"created_by_name"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func NormalizeAnnouncementStyle(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "info", "warning", "danger", "success":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "gold"
	}
}

func NormalizeAnnouncementSpeed(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "slow", "fast":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "normal"
	}
}

func (an *Announcement) DurationCSS() string {
	if an == nil {
		return "24s"
	}
	switch an.Speed {
	case "slow":
		return "38s"
	case "fast":
		return "14s"
	default:
		return "24s"
	}
}
