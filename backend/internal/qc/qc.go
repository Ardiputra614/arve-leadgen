// Package qc berisi aturan QC otomatis dan normalisasi data prospek.
// Prinsip: hanya prospek dengan bukti lengkap dan skor High Fit yang disetujui. Ragu = buang atau tahan.
package qc

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Criterion adalah satu kriteria rubrik skor.
type Criterion struct {
	Key   string
	Label string
	Max   int
}

// Rubric: skor 0–100 mengukur kecocokan dengan ICP, bukan peluang membeli.
var Rubric = []Criterion{
	{"business_type", "Kecocokan jenis bisnis", 30},
	{"product_need", "Kecocokan kebutuhan produk", 25},
	{"location", "Kecocokan lokasi", 20},
	{"data_validity", "Validitas data", 15},
	{"activity", "Bukti aktivitas bisnis publik", 10},
}

const (
	HighFit       = 80
	MaxSourceAge  = 30 * 24 * time.Hour
	MaxNameLength = 160
)

type Source struct {
	URL        string    `json:"url"`
	Evidence   string    `json:"evidence"`
	VerifiedAt time.Time `json:"verified_at"`
}

type Score struct {
	Score    int    `json:"score"`
	Evidence string `json:"evidence"`
}

// Input adalah satu prospek yang dikirim agent.
type Input struct {
	Name         string           `json:"name"`
	Category     string           `json:"category"`
	City         string           `json:"city"`
	Province     string           `json:"province"`
	Website      string           `json:"website"`
	CompanyEmail string           `json:"company_email"`
	CompanyPhone string           `json:"company_phone"`
	Sources      []Source         `json:"sources"`
	Criteria     map[string]Score `json:"criteria"`
	Flags        []string         `json:"flags"`
}

// CriterionResult disimpan per prospek untuk ditampilkan di dashboard dan laporan.
type CriterionResult struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Max      int    `json:"max"`
	Score    int    `json:"score"`
	Evidence string `json:"evidence"`
	Unknown  bool   `json:"unknown"`
}

type Decision struct {
	Status   string // approved | rejected | needs_review
	Reason   string // kode alasan, kosong bila approved
	Score    int
	Criteria []CriterionResult
	Clean    Input // data yang sudah dibersihkan (email pribadi dibuang, dsb.)
}

// Brief yang relevan untuk QC.
type Brief struct {
	Cities []string
}

var freeMail = map[string]bool{"gmail.com": true, "yahoo.com": true, "yahoo.co.id": true, "hotmail.com": true,
	"outlook.com": true, "live.com": true, "icloud.com": true, "ymail.com": true, "aol.com": true, "proton.me": true,
	"protonmail.com": true, "mail.com": true, "gmx.com": true}

var sensitiveFlags = map[string]bool{"large_company": true, "public_institution": true, "public_figure": true}

// Evaluate menerapkan aturan QC otomatis. now dipakai untuk mengecek umur verifikasi.
func Evaluate(in Input, b Brief, now time.Time) Decision {
	in = Clean(in)
	d := Decision{Clean: in}
	total, unknown := 0, false
	for _, c := range Rubric {
		s := in.Criteria[c.Key]
		r := CriterionResult{Key: c.Key, Label: c.Label, Max: c.Max, Evidence: strings.TrimSpace(s.Evidence)}
		if r.Evidence == "" {
			r.Unknown = true
			unknown = true
		} else {
			r.Score = clamp(s.Score, 0, c.Max)
		}
		total += r.Score
		d.Criteria = append(d.Criteria, r)
	}
	d.Score = total

	reject := func(reason string) Decision { d.Status, d.Reason = "rejected", reason; return d }
	if in.Name == "" || in.Category == "" || in.City == "" {
		return reject("data_incomplete")
	}
	if !hasFreshSource(in.Sources, now) {
		return reject("no_verified_source")
	}
	if in.Website == "" && in.CompanyEmail == "" && in.CompanyPhone == "" {
		return reject("no_company_contact")
	}
	if len(b.Cities) > 0 && !cityAllowed(in.City, b.Cities) {
		return reject("out_of_area")
	}
	for _, f := range in.Flags {
		if sensitiveFlags[f] {
			d.Status, d.Reason = "needs_review", "sensitive_entity"
			return d
		}
	}
	if unknown {
		return reject("missing_evidence")
	}
	if total < HighFit {
		return reject("below_threshold")
	}
	d.Status = "approved"
	return d
}

// Clean merapikan input dan membuang data yang tidak boleh disimpan.
func Clean(in Input) Input {
	in.Name = cut(squash(in.Name), MaxNameLength)
	in.Category = cut(squash(in.Category), 80)
	in.City = cut(squash(in.City), 80)
	in.Province = cut(squash(in.Province), 80)
	in.Website = strings.TrimSpace(in.Website)
	if in.Website != "" && Domain(in.Website) == "" {
		in.Website = ""
	}
	in.CompanyEmail = strings.ToLower(strings.TrimSpace(in.CompanyEmail))
	if !validCompanyEmail(in.CompanyEmail) {
		in.CompanyEmail = "" // email pribadi atau tidak valid tidak disimpan
	}
	in.CompanyPhone = cut(strings.TrimSpace(in.CompanyPhone), 32)
	var src []Source
	for _, s := range in.Sources {
		if u, err := url.Parse(strings.TrimSpace(s.URL)); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" {
			s.URL, s.Evidence = u.String(), cut(squash(s.Evidence), 500)
			src = append(src, s)
		}
	}
	in.Sources = src
	return in
}

var emailRe = regexp.MustCompile(`^[a-z0-9._%+\-]+@([a-z0-9\-]+\.)+[a-z]{2,}$`)

func validCompanyEmail(e string) bool {
	if e == "" || !emailRe.MatchString(e) {
		return false
	}
	return !freeMail[e[strings.LastIndex(e, "@")+1:]]
}

func hasFreshSource(src []Source, now time.Time) bool {
	for _, s := range src {
		if !s.VerifiedAt.IsZero() && !s.VerifiedAt.After(now.Add(time.Hour)) && now.Sub(s.VerifiedAt) <= MaxSourceAge {
			return true
		}
	}
	return false
}

func cityAllowed(city string, allowed []string) bool {
	c := NormCity(city)
	for _, a := range allowed {
		if NormCity(a) == c {
			return true
		}
	}
	return false
}

// Domain mengembalikan host tanpa www., huruf kecil. Kosong bila bukan URL web yang valid.
func Domain(website string) string {
	w := strings.TrimSpace(website)
	if w == "" {
		return ""
	}
	if !strings.Contains(w, "://") {
		w = "https://" + w
	}
	u, err := url.Parse(w)
	if err != nil || u.Host == "" || !strings.Contains(u.Hostname(), ".") {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// NormName: huruf kecil, hanya huruf/angka, tanpa awalan badan usaha.
func NormName(s string) string {
	s = strings.TrimSpace(nonAlnum.ReplaceAllString(strings.ToLower(s), " "))
	for _, p := range []string{"pt ", "cv ", "ud "} {
		s = strings.TrimPrefix(s, p)
	}
	return strings.Join(strings.Fields(s), " ")
}

func NormCity(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, p := range []string{"kota ", "kabupaten ", "kab. ", "kab "} {
		s = strings.TrimPrefix(s, p)
	}
	return strings.Join(strings.Fields(nonAlnum.ReplaceAllString(s, " ")), " ")
}

// SuppressionHashes mengembalikan hash yang dicek terhadap suppression list.
func SuppressionHashes(name, city, website string) []string {
	var out []string
	if d := Domain(website); d != "" {
		out = append(out, Hash("domain:"+d))
	}
	if n := NormName(name); n != "" {
		out = append(out, Hash("name_city:"+n+"|"+NormCity(city)))
	}
	return out
}

func Hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func squash(s string) string { return strings.Join(strings.Fields(s), " ") }

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
