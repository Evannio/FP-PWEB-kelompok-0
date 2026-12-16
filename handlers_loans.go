package main

import (
	"database/sql"
	"html/template"
	"net/http"
	"strconv"
	"strings"
)

type availableLoanBook struct {
	ID     int
	Title  string
	Author string
	Stock  int
}

type loanRow struct {
	ID          int    `json:"id"`
	UserID      int    `json:"user_id"`
	Username    string `json:"username"`
	Role        string `json:"role"`
	BookID      int    `json:"book_id"`
	BookTitle   string `json:"book_title"`
	ISBN        string `json:"isbn"`
	LoanType    string `json:"loan_type"`
	BorrowedAt  string `json:"borrowed_at"`
	DueDate     string `json:"due_date"`
	ReturnedAt  string `json:"returned_at"`
	CancelledAt string `json:"cancelled_at"`
	Status      string `json:"status"`
}

type loansPageData struct {
	Session *Session
	Loans   []loanRow
	Books   []availableLoanBook
	Error   string
	Success string
	Period  string
}

func loanSelectSQL() string {
	return `
		SELECT
			l.id, l.user_id, u.username, u.role,
			l.book_id, b.title, COALESCE(b.isbn, ''), l.loan_type,
			DATE_FORMAT(l.borrowed_at, '%Y-%m-%d %H:%i'),
			COALESCE(DATE_FORMAT(l.due_date, '%Y-%m-%d'), ''),
			COALESCE(DATE_FORMAT(l.returned_at, '%Y-%m-%d %H:%i'), ''),
			COALESCE(DATE_FORMAT(l.cancelled_at, '%Y-%m-%d %H:%i'), ''),
			l.status
		FROM loans l
		INNER JOIN users u ON u.id = l.user_id
		INNER JOIN books b ON b.id = l.book_id
	`
}

func scanLoan(scanner interface{ Scan(...any) error }) (loanRow, error) {
	var item loanRow
	err := scanner.Scan(
		&item.ID, &item.UserID, &item.Username, &item.Role,
		&item.BookID, &item.BookTitle, &item.ISBN, &item.LoanType,
		&item.BorrowedAt, &item.DueDate, &item.ReturnedAt,
		&item.CancelledAt, &item.Status,
	)
	return item, err
}

func fetchLoansForSession(sess *Session, statusFilter string) ([]loanRow, error) {
	query := loanSelectSQL() + " WHERE 1=1"
	args := []any{}
	if sess.Role != "admin" {
		query += " AND l.user_id = ?"
		args = append(args, sess.UserID)
	}
	if statusFilter != "" {
		query += " AND l.status = ?"
		args = append(args, statusFilter)
	}
	query += " ORDER BY l.borrowed_at DESC, l.id DESC"

	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]loanRow, 0)
	for rows.Next() {
		item, err := scanLoan(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

func fetchLoanByID(id int) (loanRow, error) {
	return scanLoan(db.QueryRow(loanSelectSQL()+" WHERE l.id = ? LIMIT 1", id))
}

func fetchAvailableLoanBooks() ([]availableLoanBook, error) {
	rows, err := db.Query(`
		SELECT id, title, author, stock
		FROM books
		WHERE stock > 0
		ORDER BY title ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]availableLoanBook, 0)
	for rows.Next() {
		var book availableLoanBook
		if err := rows.Scan(&book.ID, &book.Title, &book.Author, &book.Stock); err != nil {
			return nil, err
		}
		list = append(list, book)
	}
	return list, rows.Err()
}

func renderLoans(w http.ResponseWriter, statusCode int, sess *Session, statusFilter, errorMessage, successMessage string) {
	if statusFilter != "" && statusFilter != "active" && statusFilter != "returned" && statusFilter != "cancelled" {
		statusFilter = ""
	}
	loans, err := fetchLoansForSession(sess, statusFilter)
	if err != nil {
		http.Error(w, "Gagal mengambil data sirkulasi.", http.StatusInternalServerError)
		return
	}
	books, err := fetchAvailableLoanBooks()
	if err != nil {
		http.Error(w, "Gagal mengambil daftar buku.", http.StatusInternalServerError)
		return
	}

	tmpl, err := template.ParseFiles("templates/loans.html", "templates/navbar.html")
	if err != nil {
		http.Error(w, "Template sirkulasi tidak dapat dibuka.", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(statusCode)
	_ = tmpl.Execute(w, loansPageData{
		Session: sess,
		Loans:   loans,
		Books:   books,
		Error:   errorMessage,
		Success: successMessage,
		Period:  loanPeriodDescription(),
	})
}

func handleLoans(w http.ResponseWriter, r *http.Request, sess *Session) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	message := ""
	switch r.URL.Query().Get("status") {
	case "created":
		message = "Transaksi berhasil dibuat."
	case "returned":
		message = "Buku berhasil dikembalikan / sesi baca selesai."
	case "cancelled":
		message = "Transaksi berhasil dibatalkan."
	}
	renderLoans(w, http.StatusOK, sess, r.URL.Query().Get("filter"), "", message)
}

func handleLoanCreate(w http.ResponseWriter, r *http.Request, sess *Session) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !csrfOK(r, sess) {
		http.Error(w, "Invalid CSRF token", http.StatusForbidden)
		return
	}
	if !loanMutationLimiter.allow(clientIP(r)) {
		renderLoans(w, http.StatusTooManyRequests, sess, "", "Terlalu banyak transaksi. Coba lagi dalam satu menit.", "")
		return
	}
	loanMutationLimiter.recordFailure(clientIP(r))

	bookID, err := strconv.Atoi(strings.TrimSpace(r.FormValue("book_id")))
	if err != nil || bookID <= 0 {
		renderLoans(w, http.StatusBadRequest, sess, "", "Pilih buku yang valid.", "")
		return
	}
	loanType := strings.TrimSpace(r.FormValue("loan_type"))
	if _, _, err := createLoan(sess, bookID, loanType); err != nil {
		code, message := loanErrorStatus(err)
		renderLoans(w, code, sess, "", message, "")
		return
	}
	http.Redirect(w, r, "/loans?status=created", http.StatusSeeOther)
}

func handleLoanReturn(w http.ResponseWriter, r *http.Request, sess *Session) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !csrfOK(r, sess) {
		http.Error(w, "Invalid CSRF token", http.StatusForbidden)
		return
	}
	if !loanMutationLimiter.allow(clientIP(r)) {
		renderLoans(w, http.StatusTooManyRequests, sess, "", "Terlalu banyak perubahan transaksi. Coba lagi dalam satu menit.", "")
		return
	}
	loanMutationLimiter.recordFailure(clientIP(r))

	id, err := strconv.Atoi(strings.TrimSpace(r.FormValue("loan_id")))
	if err != nil || id <= 0 {
		renderLoans(w, http.StatusBadRequest, sess, "", "ID transaksi tidak valid.", "")
		return
	}
	if err := changeLoanStatus(id, sess, "returned"); err != nil {
		code, message := loanErrorStatus(err)
		renderLoans(w, code, sess, "", message, "")
		return
	}
	http.Redirect(w, r, "/loans?status=returned", http.StatusSeeOther)
}

func handleLoanCancel(w http.ResponseWriter, r *http.Request, sess *Session) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !csrfOK(r, sess) {
		http.Error(w, "Invalid CSRF token", http.StatusForbidden)
		return
	}
	if !loanMutationLimiter.allow(clientIP(r)) {
		renderLoans(w, http.StatusTooManyRequests, sess, "", "Terlalu banyak perubahan transaksi. Coba lagi dalam satu menit.", "")
		return
	}
	loanMutationLimiter.recordFailure(clientIP(r))
	id, err := strconv.Atoi(strings.TrimSpace(r.FormValue("loan_id")))
	if err != nil || id <= 0 {
		renderLoans(w, http.StatusBadRequest, sess, "", "ID transaksi tidak valid.", "")
		return
	}
	if err := changeLoanStatus(id, sess, "cancelled"); err != nil {
		code, message := loanErrorStatus(err)
		renderLoans(w, code, sess, "", message, "")
		return
	}
	http.Redirect(w, r, "/loans?status=cancelled", http.StatusSeeOther)
}

func loanExistsForSession(id int, sess *Session) (loanRow, error) {
	item, err := fetchLoanByID(id)
	if err != nil {
		if err == sql.ErrNoRows {
			return item, loanError(http.StatusNotFound, "Transaksi tidak ditemukan.")
		}
		return item, err
	}
	if sess.Role != "admin" && item.UserID != sess.UserID {
		return item, loanError(http.StatusForbidden, "Kamu tidak memiliki akses ke transaksi ini.")
	}
	return item, nil
}
