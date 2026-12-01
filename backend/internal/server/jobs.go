package server

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/Ardiputra614/arve-leadgen/backend/internal/mailer"
	"github.com/Ardiputra614/arve-leadgen/backend/internal/payments"
	"github.com/Ardiputra614/arve-leadgen/backend/internal/store"
)

// ReconcileWindow: order sampai 48 jam ke belakang tetap dicek, agar pembayaran terlambat tetap tercatat.
const ReconcileWindow = 48 * time.Hour

var wib = time.FixedZone("WIB", 7*3600)

func (s *Server) onPaid(orderID string) {
	_ = s.st.Audit(context.Background(), "system", "order.paid", orderID, nil)
}

func (s *Server) onPaymentReview(ref, note string) {
	s.st.Alert(context.Background(), "payment_review", fmt.Sprintf("Pembayaran %s perlu dicek: %s. Order tidak diubah.", ref, note), ref)
}

// reconcileOne menanyakan status satu order ke iPaymu (pakai trx bila ada, kalau tidak cari di riwayat).
func (s *Server) reconcileOne(ctx context.Context, ref, trx, source string) payments.Outcome {
	if s.ipay == nil {
		return payments.ErrRemote
	}
	if trx != "" {
		out, _ := s.pay.Settle(ctx, ref, trx, source, "")
		return out
	}
	now := time.Now()
	for page := 1; page <= 50; page++ {
		items, total, err := s.ipay.History(ctx, now.Add(-ReconcileWindow), now, page)
		if err != nil {
			return payments.ErrRemote
		}
		for _, it := range items {
			if it.ReferenceID == ref {
				out, _ := s.pay.Settle(ctx, ref, it.TransactionID, source, "")
				return out
			}
		}
		if page >= total {
			break
		}
	}
	return payments.Pending
}

// reconcileAll: semua order belum lunas dalam jendela. Riwayat akun dibaca sampai habis (maks 50 halaman),
// karena akun iPaymu dipakai bersama beberapa proyek.
func (s *Server) reconcileAll(ctx context.Context) {
	if s.ipay == nil {
		return
	}
	pending, err := s.st.PendingForReconcile(ctx, time.Now().Add(-ReconcileWindow))
	if err != nil || len(pending) == 0 {
		return
	}
	left := map[string]bool{}
	for _, p := range pending {
		if p.TrxID != "" {
			_, _ = s.pay.Settle(ctx, p.Reference, p.TrxID, "reconcile", "")
		} else {
			left[p.Reference] = true
		}
	}
	now := time.Now()
	for page := 1; len(left) > 0 && page <= 50; page++ {
		items, total, err := s.ipay.History(ctx, now.Add(-ReconcileWindow), now, page)
		if err != nil {
			slog.Warn("rekonsiliasi: riwayat iPaymu gagal", "err", err)
			return
		}
		for _, it := range items {
			if left[it.ReferenceID] {
				delete(left, it.ReferenceID)
				_, _ = s.pay.Settle(ctx, it.ReferenceID, it.TransactionID, "reconcile", "")
			}
		}
		if page >= total {
			break
		}
	}
}

// autoDeliver mengikuti tingkat otonomi: kalibrasi menunggu pemilik, selain itu langsung dikirim.
func (s *Server) autoDeliver(ctx context.Context, campID string) {
	if s.st.SettingString(ctx, "autonomy_level", "calibration") == "calibration" {
		var exists bool
		_ = s.st.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM alerts WHERE kind='delivery_approval' AND ref=$1 AND resolved_at IS NULL)`, campID).Scan(&exists)
		if !exists {
			s.st.Alert(ctx, "delivery_approval", "Campaign siap dikirim. Mode kalibrasi: periksa prospek lalu tekan Kirim.", campID)
		}
		return
	}
	if _, err := s.deliver(ctx, campID, false); err != nil {
		slog.Warn("pengiriman otomatis gagal", "campaign", campID, "err", err)
		s.st.Alert(ctx, "delivery_failed", "Pengiriman otomatis gagal: "+err.Error(), campID)
	}
}

// deliver menandai prospek terkirim lalu mengirim email berisi CSV ke klien.
func (s *Server) deliver(ctx context.Context, campID string, force bool) (*store.Delivery, error) {
	d, err := s.st.Deliver(ctx, campID, force)
	if err != nil {
		return nil, err
	}
	_ = s.st.Audit(ctx, "system", "delivery.create", campID, map[string]any{"count": d.Count})
	var orderID string
	_ = s.st.DB.QueryRowContext(ctx, `SELECT order_id FROM campaigns WHERE id=$1`, campID).Scan(&orderID)
	rows, err := s.st.ReportRows(ctx, orderID, d.ID)
	if err != nil {
		return d, err
	}
	if !s.mail.Enabled() {
		s.st.SetDeliveryEmailStatus(ctx, d.ID, "not_configured")
		s.st.Alert(ctx, "email_not_configured", fmt.Sprintf("Laporan %s siap di portal, tapi email belum dikonfigurasi.", d.Reference), campID)
		return d, nil
	}
	body := fmt.Sprintf("Halo %s,\n\nLaporan prospek untuk order %s sudah siap: %d prospek yang lolos pemeriksaan kualitas.\n\n"+
		"File CSV terlampir. Laporan juga bisa dibuka lewat link portal yang kami kirim saat pemesanan.\n\n"+
		"Catatan: skor adalah kecocokan dengan profil target, bukan jaminan prospek membeli. Gunakan data hanya untuk penawaran B2B yang sah "+
		"dan hormati permintaan berhenti dari prospek. Data yang salah bisa dilaporkan dari portal dalam 14 hari untuk diganti.\n\nARVE Leadgen",
		d.ContactName, d.Reference, d.Count)
	att := &mailer.Attachment{Name: "prospek-" + d.Reference + ".csv", ContentType: "text/csv; charset=utf-8", Data: csvBytes(rows)}
	if err := s.mail.Send(d.Email, "Laporan prospek "+d.Reference+" — ARVE Leadgen", body, att); err != nil {
		s.st.SetDeliveryEmailStatus(ctx, d.ID, "failed")
		s.st.Alert(ctx, "email_failed", "Email laporan "+d.Reference+" gagal dikirim. Laporan tetap ada di portal.", campID)
		return d, nil
	}
	s.st.SetDeliveryEmailStatus(ctx, d.ID, "sent")
	return d, nil
}

// RunScheduler menjalankan pekerjaan berkala sampai ctx selesai.
func (s *Server) RunScheduler(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	var n int
	lastSummary := ""
	for {
		s.safe("alerts", func() { s.pushAlerts(ctx) })
		if n%5 == 0 {
			s.safe("expire", func() { s.st.ExpireOrders(ctx) })
			s.safe("reconcile", func() { s.reconcileAll(ctx) })
			s.safe("timeouts", func() { _ = s.st.TimeoutJobs(ctx) })
			s.safe("deliveries", func() {
				ids, _ := s.st.AwaitingDelivery(ctx)
				for _, id := range ids {
					s.autoDeliver(ctx, id)
				}
			})
		}
		if n%60 == 0 {
			s.safe("sessions", func() { s.st.CleanupSessions(ctx) })
		}
		if now := time.Now().In(wib); now.Hour() == 7 && lastSummary != now.Format("2006-01-02") {
			lastSummary = now.Format("2006-01-02")
			s.safe("summary", func() { s.sendSummary(ctx) })
		}
		n++
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Server) safe(name string, fn func()) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("penjadwal panik", "task", name, "panic", r)
		}
	}()
	fn()
}

// pushAlerts mengirim alert baru ke Telegram satu kali (penanda disimpan di settings).
func (s *Server) pushAlerts(ctx context.Context) {
	last := s.st.SettingInt(ctx, "alerts_pushed_until", 0)
	rows, err := s.st.DB.QueryContext(ctx, `SELECT id, kind, message, ref FROM alerts WHERE id > $1 ORDER BY id LIMIT 20`, last)
	if err != nil {
		return
	}
	type al struct {
		id                 int
		kind, message, ref string
	}
	var list []al
	for rows.Next() {
		var a al
		if rows.Scan(&a.id, &a.kind, &a.message, &a.ref) == nil {
			list = append(list, a)
		}
	}
	rows.Close()
	for _, a := range list {
		text := fmt.Sprintf("⚠️ ARVE Leadgen · %s\n%s\nRef: %s\n%s/admin", a.kind, a.message, a.ref, s.cfg.AppURL)
		if err := s.notify.Send(ctx, text); err != nil {
			slog.Warn("notifikasi gagal", "err", err)
			return // coba lagi menit berikutnya
		}
		_ = s.st.SetSetting(ctx, "alerts_pushed_until", a.id)
	}
}

func (s *Server) sendSummary(ctx context.Context) {
	m, err := s.st.DailySummary(ctx)
	if err != nil || m == nil {
		return
	}
	text := fmt.Sprintf("📊 ARVE Leadgen · 24 jam terakhir\nOrder baru: %v · lunas: %v (Rp%v)\nProspek lolos QC: %v · terkirim: %v\nOpt-out: %v · alert terbuka: %v\nMode: %s",
		m["orders_new"], m["orders_paid"], m["revenue"], m["approved"], m["delivered"], m["optouts"], m["alerts_open"],
		s.st.SettingString(ctx, "autonomy_level", "calibration"))
	_ = s.notify.Send(ctx, text)
}
