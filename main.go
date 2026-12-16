package main

import (
	"log"
	"net/http"
	"os"
	"time"
)

func main() {
	connectDB()
	defer db.Close()

	startSessionCleanup(5 * time.Minute)

	mux := http.NewServeMux()

	// Root & Auth routes
	mux.HandleFunc("/", handleRoot)
	mux.HandleFunc("/login", handleLogin)
	mux.HandleFunc("/logout", handleLogout)

	// User management route (admin only)
	mux.HandleFunc("/users", requireAdmin(handleUsers))

	// Catalog & category web routes (Member 1)
	mux.HandleFunc("/books", requireLogin(handleBooks))
	mux.HandleFunc("/books/new", requireLogin(handleBookNew))
	mux.HandleFunc("/books/lookup-isbn", requireLogin(handleBookLookupISBN))
	mux.HandleFunc("/books/create", requireLogin(handleBookCreate))
	mux.HandleFunc("/books/edit", requireLogin(handleBookEdit))
	mux.HandleFunc("/books/update", requireLogin(handleBookUpdate))
	mux.HandleFunc("/books/delete", requireLogin(handleBookDelete))
	mux.HandleFunc("/categories", requireLogin(handleCategories))

	// Secure JSON API routes for catalog (Member 1)
	mux.HandleFunc("/api/categories", handleAPICategories)
	mux.HandleFunc("/api/books", handleAPIBooksCollection)
	mux.HandleFunc("/api/books/", handleAPIBookItem)

	handler := securityHeaders(limitBody(1 << 20)(mux))

	port := os.Getenv("APP_PORT")
	if port == "" {
		port = "8080"
	}

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	log.Printf("Library catalog server running at http://localhost:%s\n", port)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal("Server error:", err)
	}
}