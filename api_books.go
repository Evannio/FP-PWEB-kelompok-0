package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type bookAPIRequest struct {
	ISBN            string `json:"isbn"`
	Title           string `json:"title"`
	Author          string `json:"author"`
	PublicationYear int    `json:"publication_year"`
	Synopsis        string `json:"synopsis"`
	CoverURL        string `json:"cover_url"`
	Stock           int    `json:"stock"`
	CategoryID      int    `json:"category_id"`
}

func writeJSON(w http.ResponseWriter, statusCode int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeJSONError(w http.ResponseWriter, statusCode int, message string) {
	writeJSON(w, statusCode, map[string]any{
		"ok":    false,
		"error": message,
	})
}

func apiRequireAuth(r *http.Request) (*Session, int, string) {
	sess := getSession(r)
	if sess == nil {
		return nil, http.StatusUnauthorized, "Authentication required"
	}
	return sess, 0, ""
}

func apiRequireCSRFAndAdmin(r *http.Request, sess *Session) (int, string) {
	if !csrfOK(r, sess) {
		return http.StatusForbidden, "Invalid or missing CSRF token"
	}
	if sess.Role != "admin" {
		return http.StatusForbidden, "Forbidden: admin role required"
	}
	return 0, ""
}

func parseBookIDFromPath(path string) (int, bool) {
	if !strings.HasPrefix(path, "/api/books/") {
		return 0, false
	}
	rawID := strings.TrimPrefix(path, "/api/books/")
	if rawID == "" || strings.Contains(rawID, "/") {
		return 0, false
	}
	id, err := strconv.Atoi(rawID)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

func decodeStrictBookJSON(r *http.Request) (bookAPIRequest, int, string) {
	var req bookAPIRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(&req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return req, http.StatusRequestEntityTooLarge, "Request body exceeds maximum allowed size"
		}
		return req, http.StatusBadRequest, "Invalid JSON payload"
	}

	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return req, http.StatusBadRequest, "Request body must contain a single JSON object"
	}

	return req, 0, ""
}

func validateBookAPIPayload(req bookAPIRequest) (bookRow, int, string) {
	b := bookRow{
		ISBN:            strings.TrimSpace(req.ISBN),
		Title:           strings.TrimSpace(req.Title),
		Author:          strings.TrimSpace(req.Author),
		PublicationYear: req.PublicationYear,
		Synopsis:        strings.TrimSpace(req.Synopsis),
		CoverURL:        sanitizeCoverURL(req.CoverURL),
		Stock:           req.Stock,
		CategoryID:      req.CategoryID,
	}

	if len(b.Title) < 2 || len(b.Title) > 200 {
		return b, http.StatusUnprocessableEntity, "Title must be between 2 and 200 characters"
	}
	if len(b.Author) < 2 || len(b.Author) > 150 {
		return b, http.StatusUnprocessableEntity, "Author must be between 2 and 150 characters"
	}
	if len(b.ISBN) > 30 {
		return b, http.StatusUnprocessableEntity, "ISBN must be at most 30 characters"
	}
	if b.CategoryID <= 0 {
		return b, http.StatusUnprocessableEntity, "Valid category_id is required"
	}
	exists, err := categoryExists(b.CategoryID)
	if err != nil {
		return b, http.StatusInternalServerError, "Database error while checking category"
	}
	if !exists {
		return b, http.StatusUnprocessableEntity, "Referenced category_id does not exist"
	}
	maxYear := time.Now().Year() + 1
	if b.PublicationYear < 1000 || b.PublicationYear > maxYear {
		return b, http.StatusUnprocessableEntity, fmt.Sprintf("publication_year must be between 1000 and %d", maxYear)
	}
	if b.Stock < 0 || b.Stock > 10000 {
		return b, http.StatusUnprocessableEntity, "stock must be between 0 and 10000"
	}
	if len(b.Synopsis) > 2000 {
		return b, http.StatusUnprocessableEntity, "synopsis must be at most 2000 characters"
	}

	return b, 0, ""
}

func handleAPICategories(w http.ResponseWriter, r *http.Request) {
	if _, code, msg := apiRequireAuth(r); code != 0 {
		writeJSONError(w, code, msg)
		return
	}
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	list, err := fetchAllCategories()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Failed to load categories")
		return
	}
	if list == nil {
		list = []categoryRow{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":   true,
		"data": list,
	})
}

func handleAPIBooksCollection(w http.ResponseWriter, r *http.Request) {
	sess, code, msg := apiRequireAuth(r)
	if code != 0 {
		writeJSONError(w, code, msg)
		return
	}

	switch r.Method {
	case http.MethodGet:
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		catID, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("category_id")))
		if catID < 0 {
			catID = 0
		}

		list, err := fetchBooks(q, catID)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "Failed to fetch books")
			return
		}
		if list == nil {
			list = []bookRow{}
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"data": list,
		})

	case http.MethodPost:
		if code, msg := apiRequireCSRFAndAdmin(r, sess); code != 0 {
			writeJSONError(w, code, msg)
			return
		}

		req, code, msg := decodeStrictBookJSON(r)
		if code != 0 {
			writeJSONError(w, code, msg)
			return
		}

		b, code, msg := validateBookAPIPayload(req)
		if code != 0 {
			writeJSONError(w, code, msg)
			return
		}

		res, err := db.Exec(`
			INSERT INTO books (isbn, title, author, publication_year, synopsis, cover_url, stock, category_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		`, b.ISBN, b.Title, b.Author, b.PublicationYear, b.Synopsis, b.CoverURL, b.Stock, b.CategoryID)
		if err != nil {
			if mysqlErrNo(err) == 1452 {
				writeJSONError(w, http.StatusUnprocessableEntity, "Invalid category_id foreign key")
				return
			}
			writeJSONError(w, http.StatusInternalServerError, "Failed to create book")
			return
		}

		newID, err := res.LastInsertId()
		if err != nil {
			writeJSON(w, http.StatusCreated, map[string]any{
				"ok": true,
			})
			return
		}

		created, err := fetchBookByID(int(newID))
		if err != nil {
			writeJSON(w, http.StatusCreated, map[string]any{
				"ok": true,
				"id": newID,
			})
			return
		}

		writeJSON(w, http.StatusCreated, map[string]any{
			"ok":   true,
			"data": created,
		})

	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func handleAPIBookItem(w http.ResponseWriter, r *http.Request) {
	sess, code, msg := apiRequireAuth(r)
	if code != 0 {
		writeJSONError(w, code, msg)
		return
	}

	id, ok := parseBookIDFromPath(r.URL.Path)
	if !ok {
		writeJSONError(w, http.StatusBadRequest, "Invalid book ID")
		return
	}

	switch r.Method {
	case http.MethodGet:
		b, err := fetchBookByID(id)
		if err == sql.ErrNoRows {
			writeJSONError(w, http.StatusNotFound, "Book not found")
			return
		}
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, "Failed to fetch book")
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"data": b,
		})

	case http.MethodPut:
		if code, msg := apiRequireCSRFAndAdmin(r, sess); code != 0 {
			writeJSONError(w, code, msg)
			return
		}

		req, code, msg := decodeStrictBookJSON(r)
		if code != 0 {
			writeJSONError(w, code, msg)
			return
		}

		b, code, msg := validateBookAPIPayload(req)
		if code != 0 {
			writeJSONError(w, code, msg)
			return
		}

		res, err := db.Exec(`
			UPDATE books
			SET isbn = ?, title = ?, author = ?, publication_year = ?, synopsis = ?, cover_url = ?, stock = ?, category_id = ?
			WHERE id = ?
		`, b.ISBN, b.Title, b.Author, b.PublicationYear, b.Synopsis, b.CoverURL, b.Stock, b.CategoryID, id)
		if err != nil {
			if mysqlErrNo(err) == 1452 {
				writeJSONError(w, http.StatusUnprocessableEntity, "Invalid category_id foreign key")
				return
			}
			writeJSONError(w, http.StatusInternalServerError, "Failed to update book")
			return
		}

		affected, _ := res.RowsAffected()
		if affected == 0 {
			writeJSONError(w, http.StatusNotFound, "Book not found")
			return
		}

		updated, err := fetchBookByID(id)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok": true,
				"id": id,
			})
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"data": updated,
		})

	case http.MethodDelete:
		if code, msg := apiRequireCSRFAndAdmin(r, sess); code != 0 {
			writeJSONError(w, code, msg)
			return
		}

		res, err := db.Exec("DELETE FROM books WHERE id = ?", id)
		if err != nil {
			if mysqlErrNo(err) == 1451 {
				writeJSONError(w, http.StatusConflict, "Book cannot be deleted because it is referenced by existing records")
				return
			}
			writeJSONError(w, http.StatusInternalServerError, "Failed to delete book")
			return
		}

		affected, _ := res.RowsAffected()
		if affected == 0 {
			writeJSONError(w, http.StatusNotFound, "Book not found")
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"deleted": id,
		})

	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}