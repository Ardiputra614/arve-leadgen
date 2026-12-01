package store

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Ardiputra614/arve-leadgen/backend/internal/ipaymu"
	"github.com/Ardiputra614/arve-leadgen/backend/internal/payments"
	"github.com/Ardiputra614/arve-leadgen/backend/internal/qc"
)

// Tes integrasi alur penuh. Jalan bila LEADGEN_TEST_DATABASE_URL diisi (database kosong khusus tes).
func testStore(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("LEADGEN_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("LEADGEN_TEST_DATABASE_URL tidak diisi")
	}
	st, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, q := range []string{`DROP SCHEMA public CASCADE`, `CREATE SCHEMA public`} {
		if _, err := st.DB.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx); err != nil { // idempoten
		t.Fatal(err)
	}
	return st
}

type checker struct{ st ipaymu.Status }

func (c checker) CheckTransaction(context.Context, string) (ipaymu.Status, error) { return c.st, nil }

func prospect(name, city, site string, score int) qc.Input {
	ev := "bukti " + name
	return qc.Input{Name: name, Category: "Bakery", City: city, Website: site, CompanyEmail: "info@" + qc.Domain(site),
		Sources: []qc.Source{{URL: site + "/tentang", Evidence: ev, VerifiedAt: time.Now().Add(-time.Hour)}},
		Criteria: map[string]qc.Score{"business_type": {Score: 30, Evidence: ev}, "product_need": {Score: score, Evidence: ev},
			"location": {Score: 20, Evidence: ev}, "data_validity": {Score: 15, Evidence: ev}, "activity": {Score: 10, Evidence: ev}}}
}

func TestFullFlow(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	// 1. Klien memesan paket Pilot (kuota 25) -> kita kecilkan kuota agar tes ringkas.
	if _, err := st.DB.ExecContext(ctx, `UPDATE packages SET quota=2 WHERE code='pilot'`); err != nil {
		t.Fatal(err)
	}
	o, err := st.CreateOrder(ctx, NewOrder{PackageCode: "pilot", Company: "Supplier Contoh", ContactName: "Budi", Email: "sales@supplier.example",
		AcceptTerms: true, Brief: qc.OrderBrief{Product: "Kemasan makanan box kue", BusinessTypes: []string{"Bakery"}, Cities: []string{"Bandung"}}})
	if err != nil || o.Status != "awaiting_payment" || !strings.HasPrefix(o.Reference, "LG-") {
		t.Fatalf("order: %+v %v", o, err)
	}
	if _, err := st.PortalOrder(ctx, o.Reference, "token-salah"); err != ErrNotFound {
		t.Fatalf("token salah harus tidak ditemukan, dapat %v", err)
	}
	if err := st.SavePayment(ctx, o.ID, o.Price, "sandbox", "https://sandbox.ipaymu.com/x", "S1"); err != nil {
		t.Fatal(err)
	}

	// 2. Callback dengan nominal kurang -> review, lalu pembayaran benar -> lunas + campaign + job.
	amt := float64(o.Price)
	low := amt - 1
	pay := &payments.Service{Repo: st, Checker: checker{ipaymu.Status{State: "PAID", ReferenceID: o.Reference, Amount: &low}}}
	if out, _ := pay.Settle(ctx, o.Reference, "T1", "callback", ""); out != payments.Review {
		t.Fatalf("harus review, dapat %v", out)
	}
	pay.Checker = checker{ipaymu.Status{State: "PAID", ReferenceID: o.Reference, Amount: &amt}}
	if out, _ := pay.Settle(ctx, o.Reference, "T1", "callback", ""); out != payments.Paid {
		t.Fatalf("harus lunas, dapat %v", out)
	}
	if out, _ := pay.Settle(ctx, o.Reference, "T1", "callback", ""); out != payments.Paid {
		t.Fatalf("callback duplikat harus tetap paid, dapat %v", out)
	}
	var jobs int
	_ = st.DB.QueryRowContext(ctx, `SELECT count(*) FROM jobs`).Scan(&jobs)
	if jobs != 1 {
		t.Fatalf("harus 1 job, dapat %d", jobs)
	}

	// 3. Opt-out sebelum riset: prospek ini harus tertolak sebagai suppressed.
	if _, err := st.OptOut(ctx, "Roti Larangan", "Bandung", "https://larangan.example", "minta dihapus"); err != nil {
		t.Fatal(err)
	}

	// 4. Agent mengambil job; job kedua tidak boleh diambil bersamaan.
	job, err := st.ClaimJob(ctx, "agent")
	if err != nil || job == nil {
		t.Fatalf("claim: %v %v", job, err)
	}
	jobID := job["job_id"].(string)
	if again, _ := st.ClaimJob(ctx, "agent"); again != nil {
		t.Fatal("tidak boleh ada dua job berjalan")
	}
	res, err := st.SubmitProspects(ctx, "agent", jobID, []qc.Input{
		prospect("Bakery Satu", "Bandung", "https://satu.example", 25),
		prospect("Bakery Satu Lagi", "Bandung", "https://satu.example", 25), // domain sama -> duplicate
		prospect("Bakery Lemah", "Bandung", "https://lemah.example", 0),     // skor rendah -> rejected
		prospect("Roti Larangan", "Bandung", "https://larangan.example", 25),
		prospect("Bakery Dua", "Kota Bandung", "https://dua.example", 20),
	})
	if err != nil {
		t.Fatal(err)
	}
	counts := res["counts"].(map[string]int)
	if counts["approved"] != 2 || counts["duplicate"] != 1 || counts["rejected"] != 1 || counts["suppressed"] != 1 {
		t.Fatalf("hasil QC salah: %v", counts)
	}
	var stored int
	_ = st.DB.QueryRowContext(ctx, `SELECT count(*) FROM prospects`).Scan(&stored)
	if stored != 2 {
		t.Fatalf("hanya prospek lolos yang disimpan, dapat %d", stored)
	}

	// 5. Job selesai -> kuota terpenuhi -> siap kirim -> kirim.
	r, err := st.CompleteJob(ctx, "agent", jobID, "selesai")
	if err != nil || r.CampaignStatus != "awaiting_delivery" {
		t.Fatalf("complete: %+v %v", r, err)
	}
	d, err := st.Deliver(ctx, r.CampaignID, false)
	if err != nil || d.Count != 2 {
		t.Fatalf("deliver: %+v %v", d, err)
	}
	rows, err := st.ReportRows(ctx, o.ID, "")
	if err != nil || len(rows) != 2 || rows[0].Sources == "" {
		t.Fatalf("report rows: %v %v", rows, err)
	}
	po, err := st.PortalOrder(ctx, o.Reference, o.Token)
	if err != nil || po.Campaign == nil || po.Campaign.Delivered != 2 || po.Campaign.Status != "delivered" {
		t.Fatalf("portal: %+v %v", po, err)
	}

	// 6. Klaim garansi -> 1 dari 2 = 50% > 10% -> campaign dijeda + alert.
	if err := st.ReportProspect(ctx, o.ID, rows[0].ID, "Usaha sudah tutup"); err != nil {
		t.Fatal(err)
	}
	var status string
	_ = st.DB.QueryRowContext(ctx, `SELECT status FROM campaigns WHERE id=$1`, r.CampaignID).Scan(&status)
	if status != "paused" {
		t.Fatalf("klaim berlebih harus menjeda campaign, dapat %s", status)
	}
	if err := st.ReportProspect(ctx, o.ID, rows[0].ID, "lagi"); err == nil {
		t.Fatal("laporan ganda harus ditolak")
	}

	// 7. Eksklusivitas: prospek yang sama tidak boleh masuk campaign lain di niche yang sama.
	o2, _ := st.CreateOrder(ctx, NewOrder{PackageCode: "pilot", Company: "Pesaing", ContactName: "Sari", Email: "a@pesaing.example",
		AcceptTerms: true, Brief: qc.OrderBrief{Product: "Kemasan makanan murah", BusinessTypes: []string{"Bakery"}, Cities: []string{"Bandung"}}})
	_ = st.SavePayment(ctx, o2.ID, o2.Price, "sandbox", "u", "s")
	amt2 := float64(o2.Price)
	pay.Checker = checker{ipaymu.Status{State: "PAID", ReferenceID: o2.Reference, Amount: &amt2}}
	if out, _ := pay.Settle(ctx, o2.Reference, "T2", "callback", ""); out != payments.Paid {
		t.Fatalf("order 2: %v", out)
	}
	job2, _ := st.ClaimJob(ctx, "agent")
	if job2 == nil {
		t.Fatal("job order 2 harus bisa diambil")
	}
	res2, _ := st.SubmitProspects(ctx, "agent", job2["job_id"].(string), []qc.Input{prospect("Bakery Dua", "Bandung", "https://dua.example", 25)})
	if res2["counts"].(map[string]int)["exclusive"] != 1 {
		t.Fatalf("harus exclusive: %v", res2["counts"])
	}

	// 8. Audit log append-only.
	_ = st.Audit(ctx, "test", "x", "", nil)
	if _, err := st.DB.ExecContext(ctx, `DELETE FROM audit_logs`); err == nil {
		t.Fatal("audit log tidak boleh dihapus")
	}

	// 9. Opt-out menghapus data yang sudah tersimpan.
	n, err := st.OptOut(ctx, "", "", "https://satu.example", "hapus")
	if err != nil || n != 1 {
		t.Fatalf("opt-out harus menghapus 1 prospek: %d %v", n, err)
	}
}

func TestAdminAuth(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	if _, err := st.EnsureOwner(ctx, "owner@arvepos.com", "pendek"); err == nil {
		t.Fatal("password pendek harus ditolak")
	}
	if ok, err := st.EnsureOwner(ctx, "owner@arvepos.com", "password-panjang-sekali"); !ok || err != nil {
		t.Fatalf("owner: %v %v", ok, err)
	}
	if ok, _ := st.EnsureOwner(ctx, "lain@arvepos.com", "password-panjang-sekali"); ok {
		t.Fatal("owner kedua tidak boleh dibuat dari env")
	}
	if _, _, err := st.Login(ctx, "owner@arvepos.com", "salah-password-ini"); err == nil {
		t.Fatal("password salah harus ditolak")
	}
	tok, a, err := st.Login(ctx, "OWNER@arvepos.com", "password-panjang-sekali")
	if err != nil || a.Role != "owner" {
		t.Fatalf("login: %v", err)
	}
	if got, _ := st.AdminBySession(ctx, tok); got == nil || got.Email != "owner@arvepos.com" {
		t.Fatal("sesi harus valid")
	}
	st.Logout(ctx, tok)
	if got, _ := st.AdminBySession(ctx, tok); got != nil {
		t.Fatal("sesi harus hilang setelah logout")
	}
	plain, err := st.CreateAgentToken(ctx, "vps")
	if err != nil {
		t.Fatal(err)
	}
	if name, ok := st.AgentByToken(ctx, plain); !ok || name != "vps" {
		t.Fatal("token agent harus valid")
	}
	var id string
	_ = st.DB.QueryRowContext(ctx, `SELECT id FROM agent_tokens WHERE name='vps'`).Scan(&id)
	_ = st.RevokeAgentToken(ctx, id)
	if _, ok := st.AgentByToken(ctx, plain); ok {
		t.Fatal("token dicabut harus ditolak")
	}
	_ = sql.ErrNoRows
}
