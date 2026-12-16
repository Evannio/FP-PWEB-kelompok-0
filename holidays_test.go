package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func withFakeNagerAPI(t *testing.T, response string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v4/Holidays/ID/2026" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, response)
	}))
	t.Cleanup(server.Close)
	t.Setenv("NAGER_DATE_BASE_URL", server.URL)
	t.Setenv("HOLIDAY_COUNTRY_CODE", "ID")

	holidayCacheMu.Lock()
	delete(holidayCache, "ID/2026")
	holidayCacheMu.Unlock()
	t.Cleanup(func() {
		holidayCacheMu.Lock()
		delete(holidayCache, "ID/2026")
		holidayCacheMu.Unlock()
	})
}

func TestCalculateLoanDueDateMovesPastNationalPublicHolidays(t *testing.T) {
	withFakeNagerAPI(t, `[
		{"date":"2026-12-27","nationalHoliday":true,"holidayTypes":["Public"]},
		{"date":"2026-12-28","nationalHoliday":true,"holidayTypes":["Public"]},
		{"date":"2026-12-29","nationalHoliday":false,"holidayTypes":["Public"]},
		{"date":"2026-12-30","nationalHoliday":true,"holidayTypes":["Observance"]}
	]`)

	wib, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	borrowedAt := time.Date(2026, time.December, 20, 10, 0, 0, 0, wib)
	dueDate, err := calculateLoanDueDate(borrowedAt, 7)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := dueDate.Format("2006-01-02"), "2026-12-29"; got != want {
		t.Fatalf("due date = %s, want %s", got, want)
	}
}

func TestCalculateLoanDueDateDoesNotShiftWeekendAlone(t *testing.T) {
	withFakeNagerAPI(t, `[]`)

	wib, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	// Seven calendar days after 2026-12-20 is Sunday 2026-12-27.
	borrowedAt := time.Date(2026, time.December, 20, 10, 0, 0, 0, wib)
	dueDate, err := calculateLoanDueDate(borrowedAt, 7)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := dueDate.Format("2006-01-02"), "2026-12-27"; got != want {
		t.Fatalf("due date = %s, want %s", got, want)
	}
}
