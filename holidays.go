package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "time/tzdata"
)

// Nager.Date v4 holiday response fields used by this application.
type nagerHoliday struct {
	Date            string   `json:"date"`
	Name            string   `json:"name"`
	CountryCode     string   `json:"countryCode"`
	NationalHoliday bool     `json:"nationalHoliday"`
	HolidayTypes    []string `json:"holidayTypes"`
}

var (
	holidayHTTPClient = &http.Client{Timeout: 8 * time.Second}
	holidayCacheMu    sync.RWMutex
	holidayCache      = make(map[string]map[string]struct{}) // country/year -> YYYY-MM-DD
)

func holidayCountryCode() string {
	code := strings.ToUpper(strings.TrimSpace(os.Getenv("HOLIDAY_COUNTRY_CODE")))
	if code == "" {
		return "ID"
	}
	return code
}

func nagerBaseURL() string {
	base := strings.TrimSpace(os.Getenv("NAGER_DATE_BASE_URL"))
	if base == "" {
		return "https://nagerholidays.com"
	}
	return strings.TrimRight(base, "/")
}

func fetchNationalHolidays(country string, year int) (map[string]struct{}, error) {
	cacheKey := fmt.Sprintf("%s/%d", country, year)

	holidayCacheMu.RLock()
	cached, ok := holidayCache[cacheKey]
	holidayCacheMu.RUnlock()
	if ok {
		return cached, nil
	}

	endpoint := fmt.Sprintf("%s/api/v4/Holidays/%s/%d", nagerBaseURL(), url.PathEscape(country), year)
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("gagal membuat request kalender hari libur: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := holidayHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Nager.Date tidak dapat dihubungi: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Nager.Date mengembalikan HTTP %d", resp.StatusCode)
	}

	var holidays []nagerHoliday
	dec := json.NewDecoder(io.LimitReader(resp.Body, 2<<20))
	if err := dec.Decode(&holidays); err != nil {
		return nil, fmt.Errorf("respons Nager.Date tidak valid: %w", err)
	}

	dates := make(map[string]struct{})
	for _, holiday := range holidays {
		if !holiday.NationalHoliday || holiday.Date == "" {
			continue
		}
		isPublicHoliday := false
		for _, holidayType := range holiday.HolidayTypes {
			if strings.EqualFold(holidayType, "Public") {
				isPublicHoliday = true
				break
			}
		}
		if !isPublicHoliday {
			continue
		}
		if _, err := time.Parse("2006-01-02", holiday.Date); err != nil {
			continue
		}
		dates[holiday.Date] = struct{}{}
	}

	holidayCacheMu.Lock()
	holidayCache[cacheKey] = dates
	holidayCacheMu.Unlock()
	return dates, nil
}

// national holidays only for due date.
func calculateLoanDueDate(borrowedAt time.Time, periodDays int) (time.Time, error) {
	if periodDays < 1 || periodDays > 90 {
		return time.Time{}, errors.New("durasi peminjaman harus berada antara 1 - 90 hari")
	}

	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		loc = time.Local
	}
	dueDate := time.Date(borrowedAt.In(loc).Year(), borrowedAt.In(loc).Month(), borrowedAt.In(loc).Day(), 0, 0, 0, 0, loc).AddDate(0, 0, periodDays)
	country := holidayCountryCode()

	// Public holiday data is fetched once per country/year and kept in memory.
	// A 31-day guard protects against bad or unexpectedly dense API data.
	for i := 0; i < 31; i++ {
		dates, err := fetchNationalHolidays(country, dueDate.Year())
		if err != nil {
			return time.Time{}, err
		}
		if _, isHoliday := dates[dueDate.Format("2006-01-02")]; !isHoliday {
			return dueDate, nil
		}
		dueDate = dueDate.AddDate(0, 0, 1)
	}

	return time.Time{}, errors.New("tidak dapat menentukan tanggal jatuh tempo setelah beberapa hari libur berturut-turut")
}

func configuredLoanPeriodDays() (int, error) {
	raw := strings.TrimSpace(os.Getenv("LOAN_PERIOD_DAYS"))
	if raw == "" {
		return 7, nil
	}
	period, err := strconv.Atoi(raw)
	if err != nil || period < 1 || period > 90 {
		return 0, errors.New("LOAN_PERIOD_DAYS harus berupa angka 1 - 90")
	}
	return period, nil
}
