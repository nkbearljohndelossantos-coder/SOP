package handlers

import (
	"database/sql"
	"net/http"

	"nkb-sop-system/internal/auth"
	"nkb-sop-system/internal/models"
)

func (a *App) HandleDashboard(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	u := auth.CurrentUser(r)

	toApprove, _ := a.Workflow.ListSOPsForUser(u, "to_approve", "")
	returned, _ := a.Workflow.ListSOPsForUser(u, "my_returned", "")
	deptSOPs, _ := a.Workflow.ListSOPsForUser(u, "my_dept", "")
	myApproved, _ := a.Workflow.ListSOPsForUser(u, "my_approved", "")
	notifs := a.listNotifications(u, 6)

	if len(deptSOPs) > 6 {
		deptSOPs = deptSOPs[:6]
	}
	if len(myApproved) > 6 {
		myApproved = myApproved[:6]
	}

	a.render(w, r, "dashboard.html", PageData{
		Title:     "Dashboard",
		ActiveNav: "dashboard",
		Data: map[string]any{
			"ToApprove":     toApprove,
			"Returned":      returned,
			"DeptSOPs":      deptSOPs,
			"MyApproved":    myApproved,
			"Notifications": notifs,
		},
	})
}

func (a *App) HandleNotifications(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	notifs := a.listNotifications(u, 50)
	// Mark visible notifications as read
	_, _ = a.DB.Exec(`UPDATE notifications SET is_read = 1 WHERE user_id = ? AND is_read = 0`, u.ID)

	a.render(w, r, "notifications.html", PageData{
		Title:     "Notifications",
		ActiveNav: "notifications",
		Data:      notifs,
	})
}

func (a *App) HandleMarkAllNotifsRead(w http.ResponseWriter, r *http.Request) {
	u := auth.CurrentUser(r)
	_, _ = a.DB.Exec(`UPDATE notifications SET is_read = 1 WHERE user_id = ?`, u.ID)
	http.Redirect(w, r, "/notifications", http.StatusSeeOther)
}

func (a *App) listNotifications(user *models.User, limit int) []models.Notification {
	rows, err := a.DB.Query(`
		SELECT id, user_id, sop_id, title, message, kind, is_read, created_at
		FROM notifications
		WHERE user_id = ?
		ORDER BY created_at DESC
		LIMIT ?
	`, user.ID, limit)
	if err != nil {
		return nil
	}

	var raw []models.Notification
	for rows.Next() {
		var n models.Notification
		var sopID sql.NullInt64
		var isRead int
		if err := rows.Scan(&n.ID, &n.UserID, &sopID, &n.Title, &n.Message, &n.Kind, &isRead, &n.CreatedAt); err == nil {
			if sopID.Valid {
				id := sopID.Int64
				n.SOPID = &id
			}
			n.IsRead = isRead == 1
			raw = append(raw, n)
		}
	}
	_ = rows.Close()

	out := make([]models.Notification, 0, len(raw))
	for _, n := range raw {
		if n.SOPID != nil {
			if ok, _ := a.Workflow.CanUserAccessSOP(user, *n.SOPID); !ok {
				continue
			}
		}
		out = append(out, n)
	}
	return out
}
