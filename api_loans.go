package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
)

type loanCreateAPIRequest struct {
	BookID   int    `json:"book_id"`
	LoanType string `json:"loan_type"`
}

type loanUpdateAPIRequest struct {
	Status string `json:"status"`
}

func decodeLoanJSON(r *http.Request, target any) (int, string) {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return http.StatusRequestEntityTooLarge, "Ukuran body request melebihi batas."
		}
		return http.StatusBadRequest, "JSON tidak valid atau memiliki unknown field."
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return http.StatusBadRequest, "Body harus berisi tepat satu objek JSON."
	}
	return 0, ""
}

func parseLoanIDFromPath(path string) (int, bool) {
	if !strings.HasPrefix(path, "/api/loans/") {
		return 0, false
	}
	raw := strings.TrimPrefix(path, "/api/loans/")
	if raw == "" || strings.Contains(raw, "/") {
		return 0, false
	}
	id, err := strconv.Atoi(raw)
	return id, err == nil && id > 0
}

func handleAPILoans(w http.ResponseWriter, r *http.Request) {
	sess, code, message := apiRequireAuth(r)
	if code != 0 {
		writeJSONError(w, code, message)
		return
	}

	switch r.Method {
	case http.MethodGet:
		filter := strings.TrimSpace(r.URL.Query().Get("status"))
		if filter != "" && filter != "active" && filter != "returned" && filter != "cancelled" {
			writeJSONError(w, http.StatusBadRequest, "status harus active, returned, atau cancelled")
			return
		}
		list, err := fetchLoansForSession(sess, filter)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "Gagal mengambil transaksi")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "data": list})

	case http.MethodPost:
		if !csrfOK(r, sess) {
			writeJSONError(w, http.StatusForbidden, "CSRF token tidak valid atau tidak tersedia")
			return
		}
		if !loanMutationLimiter.allow(clientIP(r)) {
			writeJSONError(w, http.StatusTooManyRequests, "Terlalu banyak perubahan transaksi. Coba lagi dalam satu menit.")
			return
		}
		loanMutationLimiter.recordFailure(clientIP(r))

		var req loanCreateAPIRequest
		if code, message := decodeLoanJSON(r, &req); code != 0 {
			writeJSONError(w, code, message)
			return
		}
		id, dueDate, err := createLoan(sess, req.BookID, req.LoanType)
		if err != nil {
			code, message := loanErrorStatus(err)
			writeJSONError(w, code, message)
			return
		}
		created, err := fetchLoanByID(int(id))
		if err != nil {
			writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "id": id, "due_date": dueDate})
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "data": created})

	default:
		w.Header().Set("Allow", "GET, POST")
		writeJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func handleAPILoanItem(w http.ResponseWriter, r *http.Request) {
	sess, code, message := apiRequireAuth(r)
	if code != 0 {
		writeJSONError(w, code, message)
		return
	}
	id, ok := parseLoanIDFromPath(r.URL.Path)
	if !ok {
		writeJSONError(w, http.StatusBadRequest, "ID transaksi invalid")
		return
	}

	switch r.Method {
	case http.MethodGet:
		item, err := loanExistsForSession(id, sess)
		if err != nil {
			code, message := loanErrorStatus(err)
			writeJSONError(w, code, message)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "data": item})

	case http.MethodPut:
		if !csrfOK(r, sess) {
			writeJSONError(w, http.StatusForbidden, "CSRF token invalid atau tidak tersedia")
			return
		}
		if !loanMutationLimiter.allow(clientIP(r)) {
			writeJSONError(w, http.StatusTooManyRequests, "Terlalu banyak perubahan transaksi. Coba lagi dalam satu menit.")
			return
		}
		loanMutationLimiter.recordFailure(clientIP(r))

		var req loanUpdateAPIRequest
		if code, message := decodeLoanJSON(r, &req); code != 0 {
			writeJSONError(w, code, message)
			return
		}
		if req.Status != "returned" {
			writeJSONError(w, http.StatusUnprocessableEntity, `PUT hanya menerima status "returned"`)
			return
		}
		if err := changeLoanStatus(id, sess, "returned"); err != nil {
			code, message := loanErrorStatus(err)
			writeJSONError(w, code, message)
			return
		}
		updated, err := fetchLoanByID(id)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id, "status": "returned"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "data": updated})

	case http.MethodDelete:
		if !csrfOK(r, sess) {
			writeJSONError(w, http.StatusForbidden, "CSRF token invalid atau tidak tersedia")
			return
		}
		if !loanMutationLimiter.allow(clientIP(r)) {
			writeJSONError(w, http.StatusTooManyRequests, "Terlalu banyak perubahan transaksi. Coba lagi dalam satu menit.")
			return
		}
		loanMutationLimiter.recordFailure(clientIP(r))
		if err := changeLoanStatus(id, sess, "cancelled"); err != nil {
			code, message := loanErrorStatus(err)
			writeJSONError(w, code, message)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id, "status": "cancelled"})

	default:
		w.Header().Set("Allow", "GET, PUT, DELETE")
		writeJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func handleAPISession(w http.ResponseWriter, r *http.Request) {
	sess, code, message := apiRequireAuth(r)
	if code != 0 {
		writeJSONError(w, code, message)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true,
		"data": map[string]any{
			"user_id":    sess.UserID,
			"username":   sess.Username,
			"role":       sess.Role,
			"csrf_token": sess.CSRFToken,
		},
	})
}
