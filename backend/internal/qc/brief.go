package qc

import (
	"strings"
)

// OrderBrief adalah brief yang diisi klien di portal.
type OrderBrief struct {
	Product       string   `json:"product"`        // produk atau jasa klien
	BusinessTypes []string `json:"business_types"` // jenis bisnis target
	Cities        []string `json:"cities"`         // kota target
	ICP           string   `json:"icp"`            // profil pelanggan ideal
	Exclusions    string   `json:"exclusions"`     // yang dikecualikan
}

// Flag pada brief yang membuat order ditahan untuk pemilik sebelum klien membayar.
var briefFlagWords = map[string][]string{
	"personal_data_request": {"nomor hp", "no hp", "nomor wa", "whatsapp pribadi", "wa pribadi", "email pribadi",
		"data pribadi", "nik", "ktp", "alamat rumah", "nomor pribadi", "no. hp"},
	"sensitive_target": {"pemerintah", "dinas ", "instansi", "kementerian", "pemda", "sekolah negeri", "rumah sakit umum daerah", "partai"},
	"prohibited_use":   {"blast", "spam", "broadcast massal", "pinjol", "judi", "slot", "togel"},
}

// CheckBrief merapikan brief, mengembalikan pesan error (untuk klien) atau daftar flag (untuk pemilik).
func CheckBrief(b OrderBrief) (OrderBrief, string, []string) {
	b.Product = cut(squash(b.Product), 300)
	b.ICP = cut(squash(b.ICP), 600)
	b.Exclusions = cut(squash(b.Exclusions), 600)
	b.BusinessTypes = cleanList(b.BusinessTypes, 6, 60)
	b.Cities = cleanList(b.Cities, 5, 40)
	switch {
	case len([]rune(b.Product)) < 10:
		return b, "Jelaskan produk atau jasa Anda minimal 10 karakter.", nil
	case len(b.BusinessTypes) == 0:
		return b, "Isi minimal satu jenis bisnis target.", nil
	case len(b.Cities) == 0:
		return b, "Isi minimal satu kota target.", nil
	}
	text := " " + strings.ToLower(strings.Join(append([]string{b.Product, b.ICP, b.Exclusions}, append(b.BusinessTypes, b.Cities...)...), " ")) + " "
	var flags []string
	for flag, words := range briefFlagWords {
		for _, w := range words {
			if strings.Contains(text, " "+strings.TrimSpace(w)) {
				flags = append(flags, flag)
				break
			}
		}
	}
	return b, "", flags
}

func cleanList(in []string, max, maxLen int) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		s = cut(squash(s), maxLen)
		k := strings.ToLower(s)
		if s == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, s)
		if len(out) == max {
			break
		}
	}
	return out
}
