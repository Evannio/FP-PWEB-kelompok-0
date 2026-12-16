package main

import (
	"html/template"
	"net/http"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

type userRow struct {
	ID        int
	Username  string
	Role      string
	CreatedAt string
}

type usersPageData struct {
	Session *Session
	Users   []userRow
	Error   string
	Success string
}

func renderUsersPage(w http.ResponseWriter, statusCode int, sess *Session, errMsg, okMsg string) {
	rows, err := db.Query("SELECT id, username, role, DATE_FORMAT(created_at, '%Y-%m-%d %H:%i') FROM users ORDER BY id ASC")
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var list []userRow
	for rows.Next() {
		var u userRow
		if err := rows.Scan(&u.ID, &u.Username, &u.Role, &u.CreatedAt); err != nil {
			http.Error(w, "Database scan error", http.StatusInternalServerError)
			return
		}
		list = append(list, u)
	}
	if err := rows.Err(); err != nil {
		http.Error(w, "Database rows error", http.StatusInternalServerError)
		return
	}

	tmpl, err := template.ParseFiles("templates/users.html", "templates/navbar.html")
	if err != nil {
		http.Error(w, "Template error", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(statusCode)
	_ = tmpl.Execute(w, usersPageData{
		Session: sess,
		Users:   list,
		Error:   errMsg,
		Success: okMsg,
	})
}

func handleUsers(w http.ResponseWriter, r *http.Request, sess *Session) {
	if r.Method == http.MethodGet {
		okMsg := ""
		if r.URL.Query().Get("created") == "1" {
			okMsg = "Pengguna baru berhasil ditambahkan."
		}
		renderUsersPage(w, http.StatusOK, sess, "", okMsg)
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	if !csrfOK(r, sess) {
		http.Error(w, "Invalid CSRF token", http.StatusForbidden)
		return
	}

	username := strings.TrimSpace(r.FormValue("username"))
	password := r.FormValue("password")
	role := strings.TrimSpace(r.FormValue("role"))

	if len(username) < 3 || len(username) > 50 {
		renderUsersPage(w, http.StatusBadRequest, sess, "Username harus terdiri dari 3 sampai 50 karakter.", "")
		return
	}
	if len(password) < 6 {
		renderUsersPage(w, http.StatusBadRequest, sess, "Password minimal 6 karakter.", "")
		return
	}
	if role != "admin" && role != "member" && role != "non_member" {
		renderUsersPage(w, http.StatusBadRequest, sess, "Role tidak valid. Pilih admin, member, atau non_member.", "")
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		http.Error(w, "Failed to hash password", http.StatusInternalServerError)
		return
	}

	_, err = db.Exec(
		"INSERT INTO users (username, password, role) VALUES (?, ?, ?)",
		username, string(hash), role,
	)
	if err != nil {
		if mysqlErrNo(err) == 1062 {
			renderUsersPage(w, http.StatusConflict, sess, "Username sudah digunakan.", "")
			return
		}
		http.Error(w, "Failed to create user", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/users?created=1", http.StatusSeeOther)
}