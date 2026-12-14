package handlers

import (
	"net/http"
	"strings"
)

func (a *App) HandleLoginPage(w http.ResponseWriter, r *http.Request) {
	if _, err := a.Auth.UserFromRequest(r); err == nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	a.render(w, r, "login.html", PageData{
		Title: "Sign In — NKB SOP System",
	})
}

func (a *App) HandleLoginSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		a.setFlashError(w, "Invalid form submission.")
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	email := strings.TrimSpace(r.FormValue("email"))
	password := r.FormValue("password")

	u, err := a.Auth.Authenticate(email, password)
	if err != nil {
		a.render(w, r, "login.html", PageData{
			Title:      "Sign In — NKB SOP System",
			FlashError: "Invalid email or password, or account is inactive.",
			Data:       map[string]string{"Email": email},
		})
		return
	}

	if _, err := a.Auth.CreateSession(w, u.ID); err != nil {
		a.setFlashError(w, "Could not create session. Please try again.")
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *App) HandleLogout(w http.ResponseWriter, r *http.Request) {
	a.Auth.DestroySession(w, r)
	a.setFlashSuccess(w, "You have been signed out.")
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
