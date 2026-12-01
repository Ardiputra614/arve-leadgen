package qc

import "testing"

func TestCheckBrief(t *testing.T) {
	b := OrderBrief{Product: "Kemasan makanan: box kue dan paper bag", BusinessTypes: []string{"Bakery", "bakery", " Katering "}, Cities: []string{"Bandung", ""}}
	clean, msg, flags := CheckBrief(b)
	if msg != "" || len(flags) != 0 {
		t.Fatalf("brief normal harus lolos: %q %v", msg, flags)
	}
	if len(clean.BusinessTypes) != 2 || len(clean.Cities) != 1 {
		t.Fatalf("daftar harus dirapikan: %+v", clean)
	}
	if _, msg, _ := CheckBrief(OrderBrief{Product: "box", BusinessTypes: []string{"x"}, Cities: []string{"y"}}); msg == "" {
		t.Fatal("produk terlalu pendek harus ditolak")
	}
	_, _, flags = CheckBrief(OrderBrief{Product: "Kemasan makanan murah", BusinessTypes: []string{"Bakery"}, Cities: []string{"Bandung"}, ICP: "minta nomor HP pemilik"})
	if len(flags) != 1 || flags[0] != "personal_data_request" {
		t.Fatalf("permintaan data pribadi harus ditandai: %v", flags)
	}
}
