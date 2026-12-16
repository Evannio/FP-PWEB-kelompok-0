package main

import (
	"database/sql"
	"html/template"
	"net/http"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

type loginPageData struct {
	Error   string
	Message string
}

func handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if getSession(r) != nil {
		http.Redirect(w, r, "/books", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		if getSession(r) != nil {
			http.Redirect(w, r, "/books", http.StatusSeeOther)
			return
		}
		data := loginPageData{}
		if r.URL.Query().Get("logged_out") == "1" {
			data.Message = "Anda telah berhasil logout."
		}
		tmpl, err := template.ParseFiles("templates/login.html")
		if err != nil {
			http.Error(w, "Template error", http.StatusInternalServerError)
			return
		}
		_ = tmpl.Execute(w, data)
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	ip := clientIP(r)
	if !loginLimiter.allow(ip) {
		w.WriteHeader(http.StatusTooManyRequests)
		tmpl, err := template.ParseFiles("templates/login.html")
		if err == nil {
			_ = tmpl.Execute(w, loginPageData{
				Error: "Terlalu banyak percobaan login gagal. Coba lagi dalam 1 menit.",
			})
		}
		return
	}

	username := strings.TrimSpace(r.FormValue("username"))
	password := r.FormValue("password")

	if username == "" || password == "" {
		loginLimiter.recordFailure(ip)
		w.WriteHeader(http.StatusBadRequest)
		tmpl, err := template.ParseFiles("templates/login.html")
		if err == nil {
			_ = tmpl.Execute(w, loginPageData{
				Error: "Username dan password wajib diisi.",
			})
		}
		return
	}

	var id int
	var dbUsername, passwordHash, role string
	err := db.QueryRow(
		"SELECT id, username, password, role FROM users WHERE username = ? LIMIT 1",
		username,
	).Scan(&id, &dbUsername, &passwordHash, &role)

	if err != nil {
		if err != sql.ErrNoRows {
			http.Error(w, "Database error", http.StatusInternalServerError)
			return
		}
		loginLimiter.recordFailure(ip)
		w.WriteHeader(http.StatusUnauthorized)
		tmpl, err := template.ParseFiles("templates/login.html")
		if err == nil {
			_ = tmpl.Execute(w, loginPageData{
				Error: "Username atau password salah.",
			})
		}
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(password)); err != nil {
		loginLimiter.recordFailure(ip)
		w.WriteHeader(http.StatusUnauthorized)
		tmpl, err := template.ParseFiles("templates/login.html")
		if err == nil {
			_ = tmpl.Execute(w, loginPageData{
				Error: "Username atau password salah.",
			})
		}
		return
	}

	loginLimiter.reset(ip)
	if _, err := createSession(w, id, dbUsername, role); err != nil {
		http.Error(w, "Failed to create session", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/books", http.StatusSeeOther)
}

func handleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sess := getSession(r)
	if sess != nil && !csrfOK(r, sess) {
		http.Error(w, "Invalid CSRF token", http.StatusForbidden)
		return
	}
	destroySession(w, r)
	http.Redirect(w, r, "/login?logged_out=1", http.StatusSeeOther)
}