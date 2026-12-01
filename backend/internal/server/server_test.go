package server

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/Ardiputra614/arve-leadgen/backend/internal/store"
)

func TestCSVInjectionNeutralized(t *testing.T) {
	for in, want := range map[string]string{"=HYPERLINK(\"x\")": "'=HYPERLINK(\"x\")", "+62": "'+62", "Bakery": "Bakery", "": ""} {
		if got := safeCell(in); got != want {
			t.Errorf("safeCell(%q) = %q, harus %q", in, got, want)
		}
	}
}

func TestWriteCSV(t *testing.T) {
	var b bytes.Buffer
	err := writeCSV(&b, []store.ReportRow{{Name: "=cmd", Category: "Bakery", City: "Bandung", Score: 92, Fit: "High Fit",
		Sources: "https://a.example", VerifiedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}})
	if err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if !strings.HasPrefix(out, "\xEF\xBB\xBFnama_usaha,") || !strings.Contains(out, "'=cmd,Bakery,Bandung") || !strings.Contains(out, "2026-12-01") {
		t.Fatalf("CSV salah:\n%s", out)
	}
}

func TestLimiter(t *testing.T) {
	l := newLimiter()
	for i := 0; i < 3; i++ {
		if !l.allow("k", 3, time.Minute) {
			t.Fatal("harus diizinkan")
		}
	}
	if l.allow("k", 3, time.Minute) {
		t.Fatal("percobaan ke-4 harus ditolak")
	}
	if !l.allow("lain", 3, time.Minute) {
		t.Fatal("kunci lain tidak terpengaruh")
	}
}
