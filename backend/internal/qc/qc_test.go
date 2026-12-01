package qc

import (
	"testing"
	"time"
)

var now = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func good() Input {
	return Input{
		Name: "Bakery Contoh Dago", Category: "Bakery", City: "Kota Bandung", Website: "https://www.bakery-dago.example",
		CompanyEmail: "halo@bakery-dago.example",
		Sources:      []Source{{URL: "https://bakery-dago.example/tentang", Evidence: "Produksi kue harian", VerifiedAt: now.Add(-time.Hour)}},
		Criteria: map[string]Score{
			"business_type": {Score: 30, Evidence: "Halaman tentang menyebut bakery"},
			"product_need":  {Score: 22, Evidence: "Menjual kue kemasan"},
			"location":      {Score: 20, Evidence: "Alamat di Bandung"},
			"data_validity": {Score: 13, Evidence: "Website aktif"},
			"activity":      {Score: 8, Evidence: "Unggahan 6 hari lalu"},
		},
	}
}

var brief = Brief{Cities: []string{"Bandung", "Cimahi"}}

func TestApproveHighFit(t *testing.T) {
	d := Evaluate(good(), brief, now)
	if d.Status != "approved" || d.Score != 93 {
		t.Fatalf("harus approved skor 93, dapat %s %d (%s)", d.Status, d.Score, d.Reason)
	}
}

func TestRejections(t *testing.T) {
	cases := map[string]func(*Input){
		"missing_evidence":   func(i *Input) { i.Criteria["activity"] = Score{Score: 10, Evidence: ""} },
		"below_threshold":    func(i *Input) { i.Criteria["product_need"] = Score{Score: 5, Evidence: "lemah"} },
		"no_verified_source": func(i *Input) { i.Sources[0].VerifiedAt = now.Add(-40 * 24 * time.Hour) },
		"out_of_area":        func(i *Input) { i.City = "Surabaya" },
		"data_incomplete":    func(i *Input) { i.Category = "  " },
		"no_company_contact": func(i *Input) { i.Website, i.CompanyEmail = "", "" },
	}
	for want, mutate := range cases {
		in := good()
		in.Criteria = map[string]Score{}
		for k, v := range good().Criteria {
			in.Criteria[k] = v
		}
		in.Sources = append([]Source(nil), good().Sources...)
		mutate(&in)
		if d := Evaluate(in, brief, now); d.Status != "rejected" || d.Reason != want {
			t.Errorf("%s: dapat %s/%s", want, d.Status, d.Reason)
		}
	}
}

func TestFutureSourceRejected(t *testing.T) {
	in := good()
	in.Sources[0].VerifiedAt = now.Add(48 * time.Hour)
	if d := Evaluate(in, brief, now); d.Reason != "no_verified_source" {
		t.Fatalf("tanggal verifikasi di masa depan harus ditolak, dapat %s", d.Reason)
	}
}

func TestSensitiveEntityHeld(t *testing.T) {
	in := good()
	in.Flags = []string{"public_institution"}
	if d := Evaluate(in, brief, now); d.Status != "needs_review" {
		t.Fatalf("entitas sensitif harus ditahan, dapat %s", d.Status)
	}
}

func TestPersonalEmailDropped(t *testing.T) {
	in := good()
	in.CompanyEmail = "pemilik.toko@gmail.com"
	d := Evaluate(in, brief, now)
	if d.Clean.CompanyEmail != "" {
		t.Fatal("email gratisan harus dibuang")
	}
	if d.Status != "approved" {
		t.Fatalf("masih punya website, harus approved: %s", d.Reason)
	}
}

func TestScoreClamped(t *testing.T) {
	in := good()
	in.Criteria["business_type"] = Score{Score: 99, Evidence: "x"}
	if d := Evaluate(in, brief, now); d.Criteria[0].Score != 30 {
		t.Fatalf("skor harus dibatasi bobot maksimal, dapat %d", d.Criteria[0].Score)
	}
}

func TestNormalization(t *testing.T) {
	if Domain("WWW.Bakery-Dago.example/path") != "bakery-dago.example" {
		t.Fatal("domain salah")
	}
	if Domain("bukan url") != "" {
		t.Fatal("bukan URL harus kosong")
	}
	if NormName("PT. Roti  Enak!") != "roti enak" {
		t.Fatalf("nama: %q", NormName("PT. Roti  Enak!"))
	}
	if NormCity("Kab. Bandung Barat") != "bandung barat" {
		t.Fatal("kota salah")
	}
	h := SuppressionHashes("Roti Enak", "Kota Bandung", "https://roti.example")
	if len(h) != 2 || h[0] != Hash("domain:roti.example") {
		t.Fatalf("hash suppression salah: %v", h)
	}
}
