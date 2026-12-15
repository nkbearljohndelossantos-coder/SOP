package auth

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"nkb-sop-system/internal/models"
)

const (
	SessionCookieName = "nkb_sop_session"
	SessionDuration   = 24 * time.Hour * 7 // 7 days
)

var (
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrInactiveUser       = errors.New("account is inactive")
)

type Service struct {
	db           *sql.DB
	secureCookie bool
}

func NewService(db *sql.DB, secureCookie bool) *Service {
	return &Service{db: db, secureCookie: secureCookie}
}

func HashPassword(plain string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func CheckPassword(hash, plain string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)) == nil
}

func (s *Service) Authenticate(email, password string) (*models.User, error) {
	email = strings.TrimSpace(strings.ToLower(email))
	u, err := s.GetUserByEmail(email)
	if err != nil {
		return nil, ErrInvalidCredentials
	}
	if !u.IsActive {
		return nil, ErrInactiveUser
	}
	if !CheckPassword(u.PasswordHash, password) {
		return nil, ErrInvalidCredentials
	}
	return u, nil
}

func (s *Service) CreateSession(w http.ResponseWriter, userID int64) (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	token := hex.EncodeToString(buf)
	expires := time.Now().Add(SessionDuration)

	_, err := s.db.Exec(`INSERT INTO sessions (token, user_id, expires_at) VALUES (?, ?, ?)`, token, userID, expires)
	if err != nil {
		return "", err
	}

	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		Secure:   s.secureCookie,
		SameSite: http.SameSiteLaxMode,
	})
	return token, nil
}

func (s *Service) DestroySession(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(SessionCookieName); err == nil && c.Value != "" {
		_, _ = s.db.Exec(`DELETE FROM sessions WHERE token = ?`, c.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.secureCookie,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Service) UserFromRequest(r *http.Request) (*models.User, error) {
	c, err := r.Cookie(SessionCookieName)
	if err != nil || c.Value == "" {
		return nil, sql.ErrNoRows
	}
	var userID int64
	var expires time.Time
	err = s.db.QueryRow(`SELECT user_id, expires_at FROM sessions WHERE token = ?`, c.Value).Scan(&userID, &expires)
	if err != nil {
		return nil, err
	}
	if time.Now().After(expires) {
		_, _ = s.db.Exec(`DELETE FROM sessions WHERE token = ?`, c.Value)
		return nil, sql.ErrNoRows
	}
	u, err := s.GetUserByID(userID)
	if err != nil || !u.IsActive {
		return nil, sql.ErrNoRows
	}
	return u, nil
}

func (s *Service) GetUserByEmail(email string) (*models.User, error) {
	return s.scanUser(s.db.QueryRow(`
		SELECT u.id, u.employee_no, u.full_name, u.email, u.password_hash, u.position,
		       u.department_id, d.name, d.code, u.role, u.is_approver, u.signature_path,
		       COALESCE(u.avatar_path, ''), COALESCE(u.theme, 'executive-gold'), u.signing_pin_hash, u.profile_locked, u.is_active, u.created_at
		FROM users u
		JOIN departments d ON d.id = u.department_id
		WHERE LOWER(u.email) = LOWER(?)
	`, email))
}

func (s *Service) GetUserByID(id int64) (*models.User, error) {
	return s.scanUser(s.db.QueryRow(`
		SELECT u.id, u.employee_no, u.full_name, u.email, u.password_hash, u.position,
		       u.department_id, d.name, d.code, u.role, u.is_approver, u.signature_path,
		       COALESCE(u.avatar_path, ''), COALESCE(u.theme, 'executive-gold'), u.signing_pin_hash, u.profile_locked, u.is_active, u.created_at
		FROM users u
		JOIN departments d ON d.id = u.department_id
		WHERE u.id = ?
	`, id))
}

func (s *Service) scanUser(row *sql.Row) (*models.User, error) {
	var u models.User
	var isApprover, profileLocked, isActive int
	err := row.Scan(
		&u.ID, &u.EmployeeNo, &u.FullName, &u.Email, &u.PasswordHash, &u.Position,
		&u.DepartmentID, &u.DepartmentName, &u.DepartmentCode, &u.Role, &isApprover,
		&u.SignaturePath, &u.AvatarPath, &u.Theme, &u.SigningPINHash, &profileLocked, &isActive, &u.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	u.FullName = models.FormatProperName(u.FullName)
	u.Position = models.FormatProperPosition(u.Position)
	u.IsApprover = isApprover == 1
	u.ProfileLocked = profileLocked == 1
	u.IsActive = isActive == 1
	return &u, nil
}
