package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type categoryRow struct {
	ID       int
	Name     string
	RackCode string
}

type bookRow struct {
	ID              int
	ISBN            string
	Title           string
	Author          string
	PublicationYear int
	Synopsis        string
	CoverURL        string
	Stock           int
	CategoryID      int
	CategoryName    string
	RackCode        string
}

type openLibraryLookupResult struct {
	Found           bool
	ISBN            string
	Title           string
	Author          string
	PublicationYear int
	CoverURL        string
	SourceURL       string
	ErrorMsg        string
}

type categoriesPageData struct {
	Session    *Session
	Categories []categoryRow
	Error      string
	Success    string
}

type booksPageData struct {
	Session    *Session
	Books      []bookRow
	Categories []categoryRow
	Query      string
	CategoryID int
	Error      string
	Success    string
}

type bookFormData struct {
	Session    *Session
	IsEdit     bool
	Book       bookRow
	Categories []categoryRow
	Lookup     *openLibraryLookupResult
	Error      string
	Success    string
}

func isCatalogManager(sess *Session) bool {
	return sess != nil && sess.Role == "admin"
}

func fetchAllCategories() ([]categoryRow, error) {
	rows, err := db.Query("SELECT id, name, rack_code FROM categories ORDER BY name ASC, id ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []categoryRow
	for rows.Next() {
		var c categoryRow
		if err := rows.Scan(&c.ID, &c.Name, &c.RackCode); err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

func categoryExists(categoryID int) (bool, error) {
	var exists int
	err := db.QueryRow("SELECT 1 FROM categories WHERE id = ? LIMIT 1", categoryID).Scan(&exists)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func fetchBooks(searchQuery string, categoryID int) ([]bookRow, error) {
	query := `
		SELECT
			b.id,
			b.isbn,
			b.title,
			b.author,
			b.publication_year,
			COALESCE(b.synopsis, ''),
			b.cover_url,
			b.stock,
			b.category_id,
			c.name,
			c.rack_code
		FROM books b
		INNER JOIN categories c ON b.category_id = c.id
		WHERE 1=1
	`
	var args []any

	q := strings.TrimSpace(searchQuery)
	if q != "" {
		like := "%" + q + "%"
		query += " AND (b.title LIKE ? OR b.author LIKE ? OR b.isbn LIKE ? OR c.name LIKE ?)"
		args = append(args, like, like, like, like)
	}

	if categoryID > 0 {
		query += " AND b.category_id = ?"
		args = append(args, categoryID)
	}

	query += " ORDER BY b.id DESC"

	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []bookRow
	for rows.Next() {
		var b bookRow
		if err := rows.Scan(
			&b.ID,
			&b.ISBN,
			&b.Title,
			&b.Author,
			&b.PublicationYear,
			&b.Synopsis,
			&b.CoverURL,
			&b.Stock,
			&b.CategoryID,
			&b.CategoryName,
			&b.RackCode,
		); err != nil {
			return nil, err
		}
		list = append(list, b)
	}
	return list, rows.Err()
}

func fetchBookByID(bookID int) (bookRow, error) {
	var b bookRow
	err := db.QueryRow(`
		SELECT
			b.id,
			b.isbn,
			b.title,
			b.author,
			b.publication_year,
			COALESCE(b.synopsis, ''),
			b.cover_url,
			b.stock,
			b.category_id,
			c.name,
			c.rack_code
		FROM books b
		INNER JOIN categories c ON b.category_id = c.id
		WHERE b.id = ?
		LIMIT 1
	`, bookID).Scan(
		&b.ID,
		&b.ISBN,
		&b.Title,
		&b.Author,
		&b.PublicationYear,
		&b.Synopsis,
		&b.CoverURL,
		&b.Stock,
		&b.CategoryID,
		&b.CategoryName,
		&b.RackCode,
	)
	return b, err
}

func cleanISBN(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if (r >= '0' && r <= '9') || r == 'X' || r == 'x' {
			b.WriteRune(r)
		}
	}
	return strings.ToUpper(b.String())
}

func parseYearLoose(raw string) int {
	digits := make([]rune, 0, 4)
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			digits = append(digits, r)
			if len(digits) == 4 {
				break
			}
		} else if len(digits) > 0 {
			break
		}
	}
	if len(digits) != 4 {
		return 0
	}
	yr, err := strconv.Atoi(string(digits))
	if err != nil || yr < 1000 || yr > 2100 {
		return 0
	}
	return yr
}

func sanitizeCoverURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	parsed, err := url.ParseRequestURI(trimmed)
	if err != nil {
		return ""
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return ""
	}
	return parsed.String()
}

func lookupBookOpenLibrary(rawISBN string) openLibraryLookupResult {
	isbn := cleanISBN(rawISBN)
	res := openLibraryLookupResult{
		ISBN: isbn,
	}
	if len(isbn) < 10 || len(isbn) > 13 {
		res.ErrorMsg = "ISBN tidak valid. Masukkan 10 atau 13 karakter ISBN."
		return res
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	endpoint := fmt.Sprintf("https://openlibrary.org/api/books?bibkeys=ISBN:%s&jscmd=data&format=json", url.QueryEscape(isbn))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		res.ErrorMsg = "Gagal menyiapkan permintaan ke Open Library."
		return res
	}
	req.Header.Set("User-Agent", "LibraryApp/1.0")

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		res.ErrorMsg = "Tidak dapat menghubungi Open Library API saat ini (timeout atau gangguan jaringan)."
		return res
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		res.ErrorMsg = fmt.Sprintf("Open Library mengembalikan status HTTP %d.", resp.StatusCode)
		return res
	}

	var payload map[string]struct {
		Title   string `json:"title"`
		URL     string `json:"url"`
		Authors []struct {
			Name string `json:"name"`
		} `json:"authors"`
		PublishDate string `json:"publish_date"`
		Cover       struct {
			Medium string `json:"medium"`
			Large  string `json:"large"`
		} `json:"cover"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		res.ErrorMsg = "Gagal memproses respons JSON dari Open Library."
		return res
	}

	item, ok := payload["ISBN:"+isbn]
	if !ok || strings.TrimSpace(item.Title) == "" {
		res.ErrorMsg = "Data buku untuk ISBN tersebut tidak ditemukan di Open Library."
		return res
	}

	var authors []string
	for _, a := range item.Authors {
		name := strings.TrimSpace(a.Name)
		if name != "" {
			authors = append(authors, name)
		}
	}

	cover := sanitizeCoverURL(item.Cover.Large)
	if cover == "" {
		cover = sanitizeCoverURL(item.Cover.Medium)
	}

	res.Found = true
	res.Title = strings.TrimSpace(item.Title)
	res.Author = strings.Join(authors, ", ")
	res.PublicationYear = parseYearLoose(item.PublishDate)
	res.CoverURL = cover
	res.SourceURL = sanitizeCoverURL(item.URL)
	return res
}

func renderBooksPage(w http.ResponseWriter, statusCode int, sess *Session, q string, catID int, errMsg, okMsg string) {
	categories, err := fetchAllCategories()
	if err != nil {
		http.Error(w, "Failed to load categories", http.StatusInternalServerError)
		return
	}

	books, err := fetchBooks(q, catID)
	if err != nil {
		http.Error(w, "Failed to load books", http.StatusInternalServerError)
		return
	}

	tmpl, err := template.ParseFiles("templates/books.html", "templates/navbar.html")
	if err != nil {
		http.Error(w, "Template error", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(statusCode)
	_ = tmpl.Execute(w, booksPageData{
		Session:    sess,
		Books:      books,
		Categories: categories,
		Query:      q,
		CategoryID: catID,
		Error:      errMsg,
		Success:    okMsg,
	})
}

func handleBooks(w http.ResponseWriter, r *http.Request, sess *Session) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	q := strings.TrimSpace(r.URL.Query().Get("q"))
	catID, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("category_id")))
	if catID < 0 {
		catID = 0
	}

	okMsg := ""
	switch r.URL.Query().Get("status") {
	case "created":
		okMsg = "Data buku berhasil ditambahkan ke katalog."
	case "updated":
		okMsg = "Data buku berhasil diperbarui."
	case "deleted":
		okMsg = "Data buku berhasil dihapus dari katalog."
	}

	renderBooksPage(w, http.StatusOK, sess, q, catID, "", okMsg)
}

func renderBookFormPage(w http.ResponseWriter, statusCode int, sess *Session, isEdit bool, book bookRow, lookup *openLibraryLookupResult, errMsg, okMsg string) {
	categories, err := fetchAllCategories()
	if err != nil {
		http.Error(w, "Failed to load categories", http.StatusInternalServerError)
		return
	}

	tmpl, err := template.ParseFiles("templates/book_form.html", "templates/navbar.html")
	if err != nil {
		http.Error(w, "Template error", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(statusCode)
	_ = tmpl.Execute(w, bookFormData{
		Session:    sess,
		IsEdit:     isEdit,
		Book:       book,
		Categories: categories,
		Lookup:     lookup,
		Error:      errMsg,
		Success:    okMsg,
	})
}

func handleBookNew(w http.ResponseWriter, r *http.Request, sess *Session) {
	if !isCatalogManager(sess) {
		http.Error(w, "Forbidden: admin access required", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	defaultBook := bookRow{
		PublicationYear: time.Now().Year(),
		Stock:           1,
	}
	renderBookFormPage(w, http.StatusOK, sess, false, defaultBook, nil, "", "")
}

func handleBookLookupISBN(w http.ResponseWriter, r *http.Request, sess *Session) {
	if !isCatalogManager(sess) {
		http.Error(w, "Forbidden: admin access required", http.StatusForbidden)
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

	bookID, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("id")))
	isEdit := bookID > 0

	draft := bookRow{
		ID:              bookID,
		ISBN:            strings.TrimSpace(r.FormValue("isbn")),
		Title:           strings.TrimSpace(r.FormValue("title")),
		Author:          strings.TrimSpace(r.FormValue("author")),
		Synopsis:        strings.TrimSpace(r.FormValue("synopsis")),
		CoverURL:        sanitizeCoverURL(r.FormValue("cover_url")),
		CategoryID:      func() int { v, _ := strconv.Atoi(r.FormValue("category_id")); return v }(),
		PublicationYear: func() int { v, _ := strconv.Atoi(r.FormValue("publication_year")); return v }(),
		Stock:           func() int { v, _ := strconv.Atoi(r.FormValue("stock")); return v }(),
	}

	lookup := lookupBookOpenLibrary(draft.ISBN)
	if !lookup.Found {
		errMsg := lookup.ErrorMsg
		if errMsg == "" {
			errMsg = "Metadata buku tidak ditemukan."
		}
		renderBookFormPage(w, http.StatusOK, sess, isEdit, draft, &lookup, errMsg, "")
		return
	}

	if draft.Title == "" && lookup.Title != "" {
		draft.Title = lookup.Title
	}
	if draft.Author == "" && lookup.Author != "" {
		draft.Author = lookup.Author
	}
	if (draft.PublicationYear <= 0 || draft.PublicationYear == time.Now().Year()) && lookup.PublicationYear > 0 {
		draft.PublicationYear = lookup.PublicationYear
	}
	if draft.CoverURL == "" && lookup.CoverURL != "" {
		draft.CoverURL = lookup.CoverURL
	}

	renderBookFormPage(w, http.StatusOK, sess, isEdit, draft, &lookup, "", "Metadata berhasil diambil dari Open Library. Periksa lalu simpan data buku.")
}

func validateBookInput(r *http.Request) (bookRow, string) {
	id, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("id")))
	isbn := strings.TrimSpace(r.FormValue("isbn"))
	title := strings.TrimSpace(r.FormValue("title"))
	author := strings.TrimSpace(r.FormValue("author"))
	synopsis := strings.TrimSpace(r.FormValue("synopsis"))
	coverURL := sanitizeCoverURL(r.FormValue("cover_url"))
	catID, errCat := strconv.Atoi(strings.TrimSpace(r.FormValue("category_id")))
	pubYear, errYear := strconv.Atoi(strings.TrimSpace(r.FormValue("publication_year")))
	stock, errStock := strconv.Atoi(strings.TrimSpace(r.FormValue("stock")))

	b := bookRow{
		ID:              id,
		ISBN:            isbn,
		Title:           title,
		Author:          author,
		PublicationYear: pubYear,
		Synopsis:        synopsis,
		CoverURL:        coverURL,
		Stock:           stock,
		CategoryID:      catID,
	}

	if len(title) < 2 || len(title) > 200 {
		return b, "Judul buku harus berisi 2 sampai 200 karakter."
	}
	if len(author) < 2 || len(author) > 150 {
		return b, "Nama penulis harus berisi 2 sampai 150 karakter."
	}
	if len(isbn) > 30 {
		return b, "ISBN maksimal 30 karakter."
	}
	if errCat != nil || catID <= 0 {
		return b, "Kategori buku wajib dipilih."
	}
	okCat, err := categoryExists(catID)
	if err != nil {
		return b, "Gagal memvalidasi kategori pada database."
	}
	if !okCat {
		return b, "Kategori yang dipilih tidak ditemukan."
	}
	maxYear := time.Now().Year() + 1
	if errYear != nil || pubYear < 1000 || pubYear > maxYear {
		return b, fmt.Sprintf("Tahun terbit harus berada di antara 1000 dan %d.", maxYear)
	}
	if errStock != nil || stock < 0 || stock > 10000 {
		return b, "Stok buku harus berupa angka antara 0 sampai 10000."
	}
	if len(synopsis) > 2000 {
		return b, "Sinopsis maksimal 2000 karakter."
	}

	return b, ""
}

func handleBookCreate(w http.ResponseWriter, r *http.Request, sess *Session) {
	if !isCatalogManager(sess) {
		http.Error(w, "Forbidden: admin access required", http.StatusForbidden)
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

	b, errMsg := validateBookInput(r)
	if errMsg != "" {
		renderBookFormPage(w, http.StatusBadRequest, sess, false, b, nil, errMsg, "")
		return
	}

	_, err := db.Exec(`
		INSERT INTO books (isbn, title, author, publication_year, synopsis, cover_url, stock, category_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, b.ISBN, b.Title, b.Author, b.PublicationYear, b.Synopsis, b.CoverURL, b.Stock, b.CategoryID)
	if err != nil {
		if mysqlErrNo(err) == 1452 {
			renderBookFormPage(w, http.StatusBadRequest, sess, false, b, nil, "Kategori tidak valid (foreign key constraint).", "")
			return
		}
		http.Error(w, "Failed to insert book", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/books?status=created", http.StatusSeeOther)
}

func handleBookEdit(w http.ResponseWriter, r *http.Request, sess *Session) {
	if !isCatalogManager(sess) {
		http.Error(w, "Forbidden: admin access required", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	id, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("id")))
	if err != nil || id <= 0 {
		http.Error(w, "Invalid book ID", http.StatusBadRequest)
		return
	}

	b, err := fetchBookByID(id)
	if err == sql.ErrNoRows {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}

	renderBookFormPage(w, http.StatusOK, sess, true, b, nil, "", "")
}

func handleBookUpdate(w http.ResponseWriter, r *http.Request, sess *Session) {
	if !isCatalogManager(sess) {
		http.Error(w, "Forbidden: admin access required", http.StatusForbidden)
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

	b, errMsg := validateBookInput(r)
	if b.ID <= 0 {
		http.Error(w, "Invalid book ID", http.StatusBadRequest)
		return
	}
	if errMsg != "" {
		renderBookFormPage(w, http.StatusBadRequest, sess, true, b, nil, errMsg, "")
		return
	}

	res, err := db.Exec(`
		UPDATE books
		SET isbn = ?, title = ?, author = ?, publication_year = ?, synopsis = ?, cover_url = ?, stock = ?, category_id = ?
		WHERE id = ?
	`, b.ISBN, b.Title, b.Author, b.PublicationYear, b.Synopsis, b.CoverURL, b.Stock, b.CategoryID, b.ID)
	if err != nil {
		if mysqlErrNo(err) == 1452 {
			renderBookFormPage(w, http.StatusBadRequest, sess, true, b, nil, "Kategori tidak valid (foreign key constraint).", "")
			return
		}
		http.Error(w, "Failed to update book", http.StatusInternalServerError)
		return
	}

	rowsAffected, _ := res.RowsAffected()
	if rowsAffected == 0 {
		http.NotFound(w, r)
		return
	}

	http.Redirect(w, r, "/books?status=updated", http.StatusSeeOther)
}

func handleBookDelete(w http.ResponseWriter, r *http.Request, sess *Session) {
	if !isCatalogManager(sess) {
		http.Error(w, "Forbidden: admin access required", http.StatusForbidden)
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

	id, err := strconv.Atoi(strings.TrimSpace(r.FormValue("id")))
	if err != nil || id <= 0 {
		http.Error(w, "Invalid book ID", http.StatusBadRequest)
		return
	}

	_, err = db.Exec("DELETE FROM books WHERE id = ?", id)
	if err != nil {
		if mysqlErrNo(err) == 1451 {
			renderBooksPage(w, http.StatusConflict, sess, "", 0, "Buku tidak dapat dihapus karena masih tercatat pada transaksi peminjaman.", "")
			return
		}
		http.Error(w, "Failed to delete book", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/books?status=deleted", http.StatusSeeOther)
}

func renderCategoriesPage(w http.ResponseWriter, statusCode int, sess *Session, errMsg, okMsg string) {
	list, err := fetchAllCategories()
	if err != nil {
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}

	tmpl, err := template.ParseFiles("templates/categories.html", "templates/navbar.html")
	if err != nil {
		http.Error(w, "Template error", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(statusCode)
	_ = tmpl.Execute(w, categoriesPageData{
		Session:    sess,
		Categories: list,
		Error:      errMsg,
		Success:    okMsg,
	})
}

func handleCategories(w http.ResponseWriter, r *http.Request, sess *Session) {
	if r.Method == http.MethodGet {
		okMsg := ""
		switch r.URL.Query().Get("status") {
		case "created":
			okMsg = "Kategori baru berhasil ditambahkan."
		case "updated":
			okMsg = "Kategori berhasil diperbarui."
		case "deleted":
			okMsg = "Kategori berhasil dihapus."
		}
		renderCategoriesPage(w, http.StatusOK, sess, "", okMsg)
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !isCatalogManager(sess) {
		http.Error(w, "Forbidden: admin access required", http.StatusForbidden)
		return
	}
	if !csrfOK(r, sess) {
		http.Error(w, "Invalid CSRF token", http.StatusForbidden)
		return
	}

	action := strings.TrimSpace(r.FormValue("action"))
	switch action {
	case "create":
		name := strings.TrimSpace(r.FormValue("name"))
		rackCode := strings.TrimSpace(r.FormValue("rack_code"))
		if rackCode == "" {
			rackCode = "A-01"
		}
		if len(name) < 2 || len(name) > 100 {
			renderCategoriesPage(w, http.StatusBadRequest, sess, "Nama kategori harus 2 sampai 100 karakter.", "")
			return
		}
		if len(rackCode) > 30 {
			renderCategoriesPage(w, http.StatusBadRequest, sess, "Kode rak maksimal 30 karakter.", "")
			return
		}
		if _, err := db.Exec("INSERT INTO categories (name, rack_code) VALUES (?, ?)", name, rackCode); err != nil {
			if mysqlErrNo(err) == 1062 {
				renderCategoriesPage(w, http.StatusConflict, sess, "Nama kategori sudah terdaftar.", "")
				return
			}
			http.Error(w, "Failed to create category", http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/categories?status=created", http.StatusSeeOther)

	case "update":
		id, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("id")))
		name := strings.TrimSpace(r.FormValue("name"))
		rackCode := strings.TrimSpace(r.FormValue("rack_code"))
		if id <= 0 || len(name) < 2 || len(name) > 100 || len(rackCode) == 0 || len(rackCode) > 30 {
			renderCategoriesPage(w, http.StatusBadRequest, sess, "Input pembaruan kategori tidak valid.", "")
			return
		}
		if _, err := db.Exec("UPDATE categories SET name = ?, rack_code = ? WHERE id = ?", name, rackCode, id); err != nil {
			if mysqlErrNo(err) == 1062 {
				renderCategoriesPage(w, http.StatusConflict, sess, "Nama kategori sudah digunakan kategori lain.", "")
				return
			}
			http.Error(w, "Failed to update category", http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/categories?status=updated", http.StatusSeeOther)

	case "delete":
		id, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("id")))
		if id <= 0 {
			renderCategoriesPage(w, http.StatusBadRequest, sess, "ID kategori tidak valid.", "")
			return
		}
		if _, err := db.Exec("DELETE FROM categories WHERE id = ?", id); err != nil {
			if mysqlErrNo(err) == 1451 {
				renderCategoriesPage(w, http.StatusConflict, sess, "Kategori tidak dapat dihapus karena masih dipakai oleh data buku.", "")
				return
			}
			http.Error(w, "Failed to delete category", http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/categories?status=deleted", http.StatusSeeOther)

	default:
		http.Error(w, "Invalid action", http.StatusBadRequest)
	}
}