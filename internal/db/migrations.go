package db

import (
	"database/sql"
	"fmt"
	"time"

	"golang.org/x/crypto/bcrypt"

	"nkb-sop-system/internal/models"
)

const schemaSQL = `
CREATE TABLE IF NOT EXISTS departments (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	code TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL UNIQUE,
	description TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS users (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	employee_no TEXT NOT NULL UNIQUE,
	full_name TEXT NOT NULL,
	email TEXT NOT NULL UNIQUE,
	password_hash TEXT NOT NULL,
	position TEXT NOT NULL,
	department_id INTEGER NOT NULL,
	role TEXT NOT NULL DEFAULT 'staff',
	is_approver INTEGER NOT NULL DEFAULT 0,
	signature_path TEXT NOT NULL DEFAULT '',
	avatar_path TEXT NOT NULL DEFAULT '',
	theme TEXT NOT NULL DEFAULT 'executive-gold',
	signing_pin_hash TEXT NOT NULL DEFAULT '',
	profile_locked INTEGER NOT NULL DEFAULT 0,
	is_active INTEGER NOT NULL DEFAULT 1,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	FOREIGN KEY (department_id) REFERENCES departments(id)
);

CREATE TABLE IF NOT EXISTS sessions (
	token TEXT PRIMARY KEY,
	user_id INTEGER NOT NULL,
	expires_at DATETIME NOT NULL,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS sops (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	doc_type TEXT NOT NULL DEFAULT 'SOP',
	doc_no TEXT NOT NULL,
	related_sop TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL,
	revision_no TEXT NOT NULL DEFAULT '00',
	supersedes TEXT NOT NULL DEFAULT 'nil',
	issue_date TEXT NOT NULL DEFAULT '',
	effective_date TEXT NOT NULL DEFAULT '',
	reason_of_changes TEXT NOT NULL DEFAULT 'Initial issue',
	source_file_name TEXT NOT NULL,
	source_file_path TEXT NOT NULL,
	current_pdf_path TEXT NOT NULL DEFAULT '',
	pdf_sha256 TEXT NOT NULL DEFAULT '',
	owner_department_id INTEGER NOT NULL,
	created_by INTEGER NOT NULL,
	creator_name_snapshot TEXT NOT NULL,
	creator_position_snapshot TEXT NOT NULL,
	creator_dept_snapshot TEXT NOT NULL,
	creator_sign_snapshot TEXT NOT NULL DEFAULT '',
	submitted_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	status TEXT NOT NULL DEFAULT 'PENDING_APPROVAL',
	is_previous INTEGER NOT NULL DEFAULT 0,
	parent_sop_id INTEGER,
	sign_layout TEXT NOT NULL DEFAULT 'classic-grid',
	return_remarks TEXT NOT NULL DEFAULT '',
	returned_by_name TEXT NOT NULL DEFAULT '',
	approved_at DATETIME,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	FOREIGN KEY (owner_department_id) REFERENCES departments(id),
	FOREIGN KEY (created_by) REFERENCES users(id)
);

CREATE TABLE IF NOT EXISTS sop_approvals (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	sop_id INTEGER NOT NULL,
	step_order INTEGER NOT NULL,
	role_label TEXT NOT NULL DEFAULT 'Approved By',
	user_id INTEGER NOT NULL,
	signer_name_snapshot TEXT NOT NULL,
	signer_position_snapshot TEXT NOT NULL,
	signer_dept_snapshot TEXT NOT NULL,
	signature_path_snapshot TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'PENDING',
	remarks TEXT NOT NULL DEFAULT '',
	acted_at DATETIME,
	FOREIGN KEY (sop_id) REFERENCES sops(id) ON DELETE CASCADE,
	FOREIGN KEY (user_id) REFERENCES users(id)
);

CREATE TABLE IF NOT EXISTS sop_departments (
	sop_id INTEGER NOT NULL,
	department_id INTEGER NOT NULL,
	distributed_at DATETIME,
	PRIMARY KEY (sop_id, department_id),
	FOREIGN KEY (sop_id) REFERENCES sops(id) ON DELETE CASCADE,
	FOREIGN KEY (department_id) REFERENCES departments(id)
);

CREATE TABLE IF NOT EXISTS sop_user_recipients (
	sop_id INTEGER NOT NULL,
	user_id INTEGER NOT NULL,
	distributed_at DATETIME,
	PRIMARY KEY (sop_id, user_id),
	FOREIGN KEY (sop_id) REFERENCES sops(id) ON DELETE CASCADE,
	FOREIGN KEY (user_id) REFERENCES users(id)
);

CREATE TABLE IF NOT EXISTS sop_acknowledgments (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	sop_id INTEGER NOT NULL,
	user_id INTEGER NOT NULL,
	acknowledged_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	UNIQUE(sop_id, user_id),
	FOREIGN KEY (sop_id) REFERENCES sops(id) ON DELETE CASCADE,
	FOREIGN KEY (user_id) REFERENCES users(id)
);

CREATE TABLE IF NOT EXISTS notifications (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id INTEGER NOT NULL,
	sop_id INTEGER,
	title TEXT NOT NULL,
	message TEXT NOT NULL,
	kind TEXT NOT NULL DEFAULT 'info',
	is_read INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
	FOREIGN KEY (sop_id) REFERENCES sops(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS audit_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id INTEGER,
	user_name TEXT NOT NULL DEFAULT '',
	sop_id INTEGER,
	sop_doc_no TEXT NOT NULL DEFAULT '',
	action TEXT NOT NULL,
	details TEXT NOT NULL DEFAULT '',
	ip_address TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS registration_invites (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	token TEXT NOT NULL UNIQUE,
	email TEXT NOT NULL DEFAULT '',
	position_hint TEXT NOT NULL DEFAULT '',
	role TEXT NOT NULL DEFAULT 'dept_head',
	is_approver INTEGER NOT NULL DEFAULT 1,
	max_uses INTEGER NOT NULL DEFAULT 0,
	use_count INTEGER NOT NULL DEFAULT 0,
	created_by INTEGER NOT NULL,
	expires_at DATETIME NOT NULL,
	used_at DATETIME,
	used_by_user_id INTEGER,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	FOREIGN KEY (created_by) REFERENCES users(id)
);

CREATE TABLE IF NOT EXISTS form_attachments (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	form_no TEXT NOT NULL,
	title TEXT NOT NULL,
	category TEXT NOT NULL DEFAULT 'Form',
	related_doc_no TEXT NOT NULL DEFAULT '',
	revision_no TEXT NOT NULL DEFAULT '00',
	description TEXT NOT NULL DEFAULT '',
	file_name TEXT NOT NULL,
	file_path TEXT NOT NULL,
	file_size INTEGER NOT NULL DEFAULT 0,
	mime_type TEXT NOT NULL DEFAULT 'application/octet-stream',
	uploaded_by INTEGER NOT NULL,
	uploader_name TEXT NOT NULL,
	uploader_position TEXT NOT NULL,
	is_public_all INTEGER NOT NULL DEFAULT 1,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	FOREIGN KEY (uploaded_by) REFERENCES users(id)
);

CREATE TABLE IF NOT EXISTS form_attachment_recipients (
	form_id INTEGER NOT NULL,
	user_id INTEGER NOT NULL,
	PRIMARY KEY (form_id, user_id),
	FOREIGN KEY (form_id) REFERENCES form_attachments(id) ON DELETE CASCADE,
	FOREIGN KEY (user_id) REFERENCES users(id)
);

CREATE TABLE IF NOT EXISTS announcements (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	message TEXT NOT NULL,
	style TEXT NOT NULL DEFAULT 'gold',
	speed TEXT NOT NULL DEFAULT 'normal',
	is_active INTEGER NOT NULL DEFAULT 1,
	created_by INTEGER NOT NULL,
	created_by_name TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	FOREIGN KEY (created_by) REFERENCES users(id)
);

CREATE INDEX IF NOT EXISTS idx_sops_status ON sops(status);
CREATE INDEX IF NOT EXISTS idx_sops_created_by ON sops(created_by);
CREATE INDEX IF NOT EXISTS idx_sop_approvals_user ON sop_approvals(user_id, status);
CREATE INDEX IF NOT EXISTS idx_notifications_user ON notifications(user_id, is_read);
`

func Migrate(conn *sql.DB) error {
	if _, err := conn.Exec(schemaSQL); err != nil {
		return fmt.Errorf("exec schema: %w", err)
	}
	if err := seedInitialData(conn); err != nil {
		return err
	}
	// Safely add profile_locked and multi-use invite columns to existing databases (no-op if already present)
	_, _ = conn.Exec(`ALTER TABLE users ADD COLUMN profile_locked INTEGER NOT NULL DEFAULT 0`)
	_, _ = conn.Exec(`ALTER TABLE users ADD COLUMN avatar_path TEXT NOT NULL DEFAULT ''`)
	_, _ = conn.Exec(`ALTER TABLE users ADD COLUMN theme TEXT NOT NULL DEFAULT 'executive-gold'`)
	_, _ = conn.Exec(`ALTER TABLE registration_invites ADD COLUMN max_uses INTEGER NOT NULL DEFAULT 0`)
	_, _ = conn.Exec(`ALTER TABLE registration_invites ADD COLUMN use_count INTEGER NOT NULL DEFAULT 0`)
	_, _ = conn.Exec(`ALTER TABLE sops ADD COLUMN is_previous INTEGER NOT NULL DEFAULT 0`)
	_, _ = conn.Exec(`ALTER TABLE sops ADD COLUMN doc_type TEXT NOT NULL DEFAULT 'SOP'`)
	_, _ = conn.Exec(`ALTER TABLE sops ADD COLUMN related_sop TEXT NOT NULL DEFAULT ''`)
	_, _ = conn.Exec(`ALTER TABLE sops ADD COLUMN sign_layout TEXT NOT NULL DEFAULT 'classic-grid'`)
	_, _ = conn.Exec(`ALTER TABLE sops ADD COLUMN parent_sop_id INTEGER`)
	// Ensure all SOP approvers are synced as copy recipients and remove any stale notifications
	// referencing SOPs the user is no longer authorized to access.
	_, _ = conn.Exec(`
		INSERT OR IGNORE INTO sop_user_recipients (sop_id, user_id, distributed_at)
		SELECT a.sop_id, a.user_id, s.approved_at
		FROM sop_approvals a
		JOIN sops s ON s.id = a.sop_id
	`)
	_, _ = conn.Exec(`
		DELETE FROM notifications
		WHERE sop_id IS NOT NULL
		  AND user_id NOT IN (SELECT id FROM users WHERE role = 'admin')
		  AND NOT EXISTS (SELECT 1 FROM sops s WHERE s.id = notifications.sop_id AND s.created_by = notifications.user_id)
		  AND NOT EXISTS (SELECT 1 FROM sop_approvals a WHERE a.sop_id = notifications.sop_id AND a.user_id = notifications.user_id)
		  AND NOT EXISTS (SELECT 1 FROM sop_user_recipients r WHERE r.sop_id = notifications.sop_id AND r.user_id = notifications.user_id)
	`)
	normalizeExistingNames(conn)
	return nil
}

func normalizeExistingNames(conn *sql.DB) {
	type row struct {
		id  int64
		val string
	}
	fixTable := func(table, col string, fn func(string) string) {
		rows, err := conn.Query(fmt.Sprintf(`SELECT id, %s FROM %s`, col, table))
		if err != nil {
			return
		}
		var list []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.id, &r.val); err == nil {
				list = append(list, r)
			}
		}
		_ = rows.Close()
		for _, r := range list {
			clean := fn(r.val)
			if clean != "" && clean != r.val {
				_, _ = conn.Exec(fmt.Sprintf(`UPDATE %s SET %s = ? WHERE id = ?`, table, col), clean, r.id)
			}
		}
	}
	fixTable("users", "full_name", models.FormatProperName)
	fixTable("users", "position", models.FormatProperPosition)
	fixTable("sops", "creator_name_snapshot", models.FormatProperName)
	fixTable("sops", "creator_position_snapshot", models.FormatProperPosition)
	fixTable("sop_approvals", "signer_name_snapshot", models.FormatProperName)
	fixTable("sop_approvals", "signer_position_snapshot", models.FormatProperPosition)
}

func seedInitialData(conn *sql.DB) error {
	var deptCount int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM departments`).Scan(&deptCount); err != nil {
		return err
	}
	if deptCount > 0 {
		return nil
	}

	depts := []struct {
		code, name, desc string
	}{
		{"IT", "IT Department", "Information Technology & Systems"},
		{"QA", "Quality Assurance", "Quality Management, Audits & Document Control"},
		{"QC", "Quality Control", "Laboratory Testing & Product Inspection"},
		{"PUR", "Purchasing", "Supplier Qualification & Procurement"},
		{"PRD", "Production", "Manufacturing & Compounding Operations"},
		{"WH", "Warehouse & Logistics", "Inventory, Storage & Dispatch"},
		{"HR", "Human Resources", "People Operations & Training"},
		{"ENG", "Engineering", "Facilities, Equipment & Maintenance"},
		{"MGT", "Management", "Executive & Plant Management"},
	}

	deptIDs := make(map[string]int64)
	for _, d := range depts {
		res, err := conn.Exec(`INSERT INTO departments (code, name, description) VALUES (?, ?, ?)`, d.code, d.name, d.desc)
		if err != nil {
			return fmt.Errorf("seed dept %s: %w", d.code, err)
		}
		id, _ := res.LastInsertId()
		deptIDs[d.code] = id
	}

	defaultPass, err := bcrypt.GenerateFromPassword([]byte("NKB@2026"), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	seedUsers := []struct {
		empNo, name, email, pos, deptCode, role string
		isApprover                              int
	}{
		{"NKB-0001", "System Administrator", "admin@nkb.local", "IT Systems Administrator", "IT", "admin", 1},
	}

	now := time.Now()
	for _, u := range seedUsers {
		_, err := conn.Exec(`
			INSERT INTO users (employee_no, full_name, email, password_hash, position, department_id, role, is_approver, is_active, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?)
		`, u.empNo, u.name, u.email, string(defaultPass), u.pos, deptIDs[u.deptCode], u.role, u.isApprover, now)
		if err != nil {
			return fmt.Errorf("seed user %s: %w", u.email, err)
		}
	}

	return nil
}
