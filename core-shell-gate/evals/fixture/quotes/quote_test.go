package quotes_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"example.com/billing/quotes/fixed"
	"example.com/billing/quotes/tiered"
)

func TestUploadQuotes(t *testing.T) {
	for _, tc := range []struct {
		name          string
		size          int
		card          string
		fixed, tiered int
	}{
		{"empty", 0, "standard", 10, 0},
		{"one unit", 1024, "standard", 12, 2},
		{"two units", 1025, "bulk", 14, 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			payload := filepath.Join(dir, "upload")
			write(t, payload, make([]byte, tc.size))
			rate := filepath.Join(dir, "fixed-rate")
			write(t, rate, []byte("2"))
			got, err := fixed.Quote(payload, rate)
			if got != tc.fixed || err != nil {
				t.Fatalf("fixed = %d, %v; want %d", got, err, tc.fixed)
			}
			price := "2"
			if tc.card == "bulk" {
				price = "3"
			}
			write(t, filepath.Join(dir, tc.card), []byte(price))
			got, err = tiered.Quote(payload, dir)
			if got != tc.tiered || err != nil {
				t.Fatalf("tiered = %d, %v; want %d", got, err, tc.tiered)
			}
		})
	}
}

func TestFixedQuoteReportsPayloadErrorFirst(t *testing.T) {
	dir := t.TempDir()
	payload := filepath.Join(dir, "missing-upload")
	_, err := fixed.Quote(payload, filepath.Join(dir, "missing-rate"))
	var pathErr *fs.PathError
	if !errors.As(err, &pathErr) || pathErr.Path != payload {
		t.Fatalf("want read error for %s, got %v", payload, err)
	}
}

func write(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}
