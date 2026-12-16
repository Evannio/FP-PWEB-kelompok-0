package main

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type loanServiceError struct {
	Status  int
	Message string
}

func (e *loanServiceError) Error() string { return e.Message }

func loanError(status int, message string) error {
	return &loanServiceError{Status: status, Message: message}
}

func loanErrorStatus(err error) (int, string) {
	var serviceErr *loanServiceError
	if errors.As(err, &serviceErr) {
		return serviceErr.Status, serviceErr.Message
	}
	return http.StatusInternalServerError, "Terjadi kesalahan pada proses sirkulasi."
}

func createLoan(sess *Session, bookID int, loanType string) (int64, string, error) {
	if sess == nil {
		return 0, "", loanError(http.StatusUnauthorized, "Silakan login terlebih dahulu.")
	}
	if bookID <= 0 {
		return 0, "", loanError(http.StatusUnprocessableEntity, "ID buku invalid.")
	}
	loanType = strings.TrimSpace(loanType)
	if loanType != "take_home" && loanType != "on_site" {
		return 0, "", loanError(http.StatusUnprocessableEntity, "Jenis transaksi harus take_home atau on_site.")
	}
	if loanType == "take_home" && sess.Role == "non_member" {
		return 0, "", loanError(http.StatusForbidden, "Non-member tidak diperbolehkan meminjam buku untuk dibawa pulang.")
	}

	var dueDate any
	dueDateText := ""
	if loanType == "take_home" {
		period, err := configuredLoanPeriodDays()
		if err != nil {
			return 0, "", loanError(http.StatusInternalServerError, err.Error())
		}

		wib, err := time.LoadLocation("Asia/Jakarta")
		if err != nil {
			wib = time.Local
		}
		due, err := calculateLoanDueDate(time.Now().In(wib), period)
		if err != nil {
			return 0, "", loanError(http.StatusServiceUnavailable, "Kalender hari libur sedang tidak tersedia. Transaksi take-home belum dibuat, coba lagi nanti.")
		}
		dueDate = due.Format("2006-01-02")
		dueDateText = due.Format("2006-01-02")
	}

	tx, err := db.Begin()
	if err != nil {
		return 0, "", err
	}
	defer tx.Rollback()

	// Atomic stock decrement prevents two concurrent users taking the last copy.
	res, err := tx.Exec("UPDATE books SET stock = stock - 1 WHERE id = ? AND stock > 0", bookID)
	if err != nil {
		return 0, "", err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return 0, "", err
	}
	if affected == 0 {
		var stock int
		err := tx.QueryRow("SELECT stock FROM books WHERE id = ?", bookID).Scan(&stock)
		if err == sql.ErrNoRows {
			return 0, "", loanError(http.StatusNotFound, "Buku tidak ditemukan.")
		}
		if err != nil {
			return 0, "", err
		}
		return 0, "", loanError(http.StatusConflict, "Stok buku habis.")
	}

	result, err := tx.Exec(`
		INSERT INTO loans (user_id, book_id, loan_type, borrowed_at, due_date, status)
		VALUES (?, ?, ?, NOW(), ?, 'active')
	`, sess.UserID, bookID, loanType, dueDate)
	if err != nil {
		return 0, "", err
	}
	loanID, err := result.LastInsertId()
	if err != nil {
		return 0, "", err
	}
	if err := tx.Commit(); err != nil {
		return 0, "", err
	}
	return loanID, dueDateText, nil
}

// changeLoanStatus closes an active loan exactly once. Both the status change
// and stock restoration are committed atomically.
func changeLoanStatus(loanID int, sess *Session, targetStatus string) error {
	if sess == nil {
		return loanError(http.StatusUnauthorized, "Silakan login terlebih dahulu.")
	}
	if loanID <= 0 {
		return loanError(http.StatusBadRequest, "ID transaksi tidak valid.")
	}
	if targetStatus != "returned" && targetStatus != "cancelled" {
		return loanError(http.StatusUnprocessableEntity, "Status tujuan tidak valid.")
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var ownerID, bookID int
	var status string
	err = tx.QueryRow(`
		SELECT user_id, book_id, status
		FROM loans
		WHERE id = ?
		FOR UPDATE
	`, loanID).Scan(&ownerID, &bookID, &status)
	if err == sql.ErrNoRows {
		return loanError(http.StatusNotFound, "Transaksi tidak ditemukan.")
	}
	if err != nil {
		return err
	}
	if sess.Role != "admin" && ownerID != sess.UserID {
		return loanError(http.StatusForbidden, "Tidak memiliki izin untuk mengubah transaksi milik pengguna lain.")
	}
	if status != "active" {
		return loanError(http.StatusConflict, "Transaksi sudah ditutup sebelumnya.")
	}

	var updateQuery string
	if targetStatus == "returned" {
		updateQuery = "UPDATE loans SET status = 'returned', returned_at = NOW() WHERE id = ? AND status = 'active'"
	} else {
		updateQuery = "UPDATE loans SET status = 'cancelled', cancelled_at = NOW() WHERE id = ? AND status = 'active'"
	}
	res, err := tx.Exec(updateQuery, loanID)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return loanError(http.StatusConflict, "Status transaksi sudah berubah. Muat ulang halaman.")
	}

	if _, err := tx.Exec("UPDATE books SET stock = stock + 1 WHERE id = ?", bookID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return nil
}

func loanPeriodDescription() string {
	period, err := configuredLoanPeriodDays()
	if err != nil {
		return "konfigurasi tidak valid"
	}
	return fmt.Sprintf("%d hari kalender", period)
}
