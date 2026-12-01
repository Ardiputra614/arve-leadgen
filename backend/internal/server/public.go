package server

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Ardiputra614/arve-leadgen/backend/internal/ipaymu"
	"github.com/Ardiputra614/arve-leadgen/backend/internal/mailer"
	"github.com/Ardiputra614/arve-leadgen/backend/internal/store"
)

func (s *Server) publicPackages(w http.ResponseWriter, r *http.Request) {
	ps, err := s.st.Packages(r.Context(), true)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"packages": ps})
}

// publicCreateOrder: klien memesan sendiri. Brief yang ditandai ditahan untuk pemilik sebelum bisa dibayar.
func (s *Server) publicCreateOrder(w http.ResponseWriter, r *http.Request) {
	if !s.limit.allow("order:"+clientIP(r), 5, time.Hour) {
		writeJSON(w, 429, map[string]any{"error": "Terlalu banyak pesanan dari jaringan ini. Coba lagi nanti."})
		return
	}
	var in store.NewOrder
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	o, err := s.st.CreateOrder(r.Context(), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	_ = s.st.Audit(r.Context(), "client:"+strings.ToLower(in.Email), "order.create", o.Reference, map[string]any{"status": o.Status, "flags": o.Flags})
	portal := s.portalURL(o.Reference, o.Token)
	resp := map[string]any{"reference": o.Reference, "token": o.Token, "status": o.Status, "portal_url": portal}
	if o.Status == "needs_review" {
		s.st.Alert(r.Context(), "brief_review", fmt.Sprintf("Order %s ditahan: brief ditandai %s.", o.Reference, strings.Join(o.Flags, ", ")), o.Reference)
	} else {
		checkout, err := s.createCheckout(r.Context(), o.ID, o.Reference, o.PackageName, o.Price, in.ContactName, in.Email, in.Phone)
		if err != nil {
			slog.Warn("checkout gagal dibuat", "ref", o.Reference, "err", err)
			resp["checkout_error"] = "Halaman bayar belum bisa dibuat. Coba lagi dari halaman order."
		} else {
			resp["checkout_url"] = checkout
		}
	}
	s.sendMail(in.Email, "Order "+o.Reference+" — ARVE Leadgen",
		fmt.Sprintf("Halo %s,\n\nTerima kasih atas pesanan paket %s.\n\nSimpan link ini untuk membayar, memantau progres, dan mengunduh laporan:\n%s\n\nLink ini bersifat rahasia. Jangan dibagikan.\n\nARVE Leadgen", in.ContactName, o.PackageName, portal), nil)
	writeJSON(w, 201, resp)
}

func (s *Server) portalURL(ref, token string) string {
	return s.cfg.AppURL + "/o/" + url.PathEscape(ref) + "?t=" + url.QueryEscape(token)
}

func (s *Server) createCheckout(ctx context.Context, orderID, ref, pkgName string, price int64, name, email, phone string) (string, error) {
	if s.ipay == nil {
		return "", ipaymu.ErrNotConfigured
	}
	back := s.cfg.AppURL + "/o/" + url.PathEscape(ref)
	c, err := s.ipay.CreatePayment(ctx, ipaymu.PaymentRequest{
		Product: []string{"ARVE Leadgen paket " + pkgName}, Qty: []int{1}, Price: []int64{price},
		ReturnURL: back + "?bayar=selesai", CancelURL: back + "?bayar=batal",
		NotifyURL:   s.cfg.AppURL + "/api/v1/payments/ipaymu/callback",
		ReferenceID: ref, BuyerName: name, BuyerEmail: email, BuyerPhone: phone, Expired: 24, ExpiredType: "hours"})
	if err != nil {
		return "", err
	}
	return c.URL, s.st.SavePayment(ctx, orderID, price, s.cfg.IpaymuEnv, c.URL, c.SessionID)
}

// portalAuth mengambil order bila token cocok. Token dikirim lewat header X-Order-Token atau query ?t=.
func (s *Server) portalAuth(w http.ResponseWriter, r *http.Request) *store.PortalOrder {
	if !s.limit.allow("portal:"+clientIP(r), 120, time.Minute) {
		writeJSON(w, 429, map[string]any{"error": "Terlalu banyak permintaan."})
		return nil
	}
	token := r.Header.Get("X-Order-Token")
	if token == "" {
		token = r.URL.Query().Get("t")
	}
	o, err := s.st.PortalOrder(r.Context(), r.PathValue("ref"), token)
	if err != nil {
		fail(w, r, err)
		return nil
	}
	return o
}

func (s *Server) portalOrder(w http.ResponseWriter, r *http.Request) {
	o := s.portalAuth(w, r)
	if o == nil {
		return
	}
	// Klien kembali dari halaman bayar: tanyakan status ke iPaymu sekarang, tanpa menunggu callback.
	if r.URL.Query().Get("check") == "1" && (o.Status == "awaiting_payment" || o.Status == "expired") &&
		s.limit.allow("check:"+o.Reference, 6, time.Minute) {
		s.reconcileOne(r.Context(), o.Reference, o.TrxID, "return")
		if fresh, err := s.st.PortalOrder(r.Context(), r.PathValue("ref"), tokenOf(r)); err == nil {
			o = fresh
		}
	}
	writeJSON(w, 200, o)
}

func tokenOf(r *http.Request) string {
	if t := r.Header.Get("X-Order-Token"); t != "" {
		return t
	}
	return r.URL.Query().Get("t")
}

// portalPay membuat ulang halaman bayar bila belum ada atau order sudah kedaluwarsa.
func (s *Server) portalPay(w http.ResponseWriter, r *http.Request) {
	o := s.portalAuth(w, r)
	if o == nil {
		return
	}
	if o.Status != "awaiting_payment" && o.Status != "expired" {
		writeJSON(w, 400, map[string]any{"error": "Order ini tidak menunggu pembayaran."})
		return
	}
	if o.Status == "awaiting_payment" && o.CheckoutURL != "" {
		writeJSON(w, 200, map[string]any{"checkout_url": o.CheckoutURL})
		return
	}
	if !s.limit.allow("pay:"+o.Reference, 5, time.Hour) {
		writeJSON(w, 429, map[string]any{"error": "Terlalu banyak percobaan. Coba lagi nanti."})
		return
	}
	if o.Status == "expired" {
		writeJSON(w, 400, map[string]any{"error": "Order kedaluwarsa. Silakan buat pesanan baru."})
		return
	}
	u, err := s.createCheckout(r.Context(), o.ID, o.Reference, o.PackageName, o.Price, o.ContactName, o.Email, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"checkout_url": u})
}

func (s *Server) portalProspects(w http.ResponseWriter, r *http.Request) {
	o := s.portalAuth(w, r)
	if o == nil {
		return
	}
	rows, err := s.st.ReportRows(r.Context(), o.ID, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, x := range rows {
		out = append(out, map[string]any{"id": x.ID, "name": x.Name, "category": x.Category, "city": x.City, "website": x.Website,
			"email": x.Email, "phone": x.Phone, "score": x.Score, "fit": x.Fit, "evidence": x.Evidence, "sources": strings.Fields(x.Sources),
			"verified_at": x.VerifiedAt, "reported": x.Reported})
	}
	writeJSON(w, 200, map[string]any{"prospects": out})
}

func (s *Server) portalCSV(w http.ResponseWriter, r *http.Request) {
	o := s.portalAuth(w, r)
	if o == nil {
		return
	}
	rows, err := s.st.ReportRows(r.Context(), o.ID, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", "prospek-"+o.Reference+".csv"))
	_ = writeCSV(w, rows)
}

func (s *Server) portalReport(w http.ResponseWriter, r *http.Request) {
	o := s.portalAuth(w, r)
	if o == nil {
		return
	}
	var in struct {
		Note string `json:"note"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	if err := s.st.ReportProspect(r.Context(), o.ID, r.PathValue("id"), in.Note); err != nil {
		fail(w, r, err)
		return
	}
	_ = s.st.Audit(r.Context(), "client:"+o.Email, "prospect.report", r.PathValue("id"), map[string]any{"note": in.Note})
	writeJSON(w, 200, map[string]any{"ok": true, "message": "Laporan diterima. Pengganti akan dicarikan otomatis."})
}

// publicOptOut: pemilik bisnis meminta datanya dihapus. Diproses otomatis.
func (s *Server) publicOptOut(w http.ResponseWriter, r *http.Request) {
	if !s.limit.allow("optout:"+clientIP(r), 10, time.Hour) {
		writeJSON(w, 429, map[string]any{"error": "Terlalu banyak permintaan."})
		return
	}
	var in struct {
		BusinessName string `json:"business_name"`
		City         string `json:"city"`
		Website      string `json:"website"`
		Reason       string `json:"reason"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	if len(in.Reason) > 300 || len(in.BusinessName) > 160 {
		writeJSON(w, 400, map[string]any{"error": "Isian terlalu panjang."})
		return
	}
	n, err := s.st.OptOut(r.Context(), in.BusinessName, in.City, in.Website, in.Reason)
	if err != nil {
		fail(w, r, err)
		return
	}
	_ = s.st.Audit(r.Context(), "public", "optout", "", map[string]any{"removed": n})
	writeJSON(w, 200, map[string]any{"ok": true, "message": "Permintaan diproses. Data usaha ini dihapus dan tidak akan dikumpulkan lagi."})
}

// ipaymuCallback: isi callback tidak dipercaya; hanya reference_id dan trx_id yang dipakai (pola ARVEPoS).
func (s *Server) ipaymuCallback(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false})
		return
	}
	data := map[string]string{}
	if strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		var raw map[string]any
		if json.Unmarshal(body, &raw) != nil {
			writeJSON(w, 400, map[string]any{"ok": false})
			return
		}
		for k, v := range raw {
			data[k] = strings.TrimSpace(fmt.Sprint(v))
		}
	} else {
		vals, err := url.ParseQuery(string(body))
		if err != nil {
			writeJSON(w, 400, map[string]any{"ok": false})
			return
		}
		for k := range vals {
			data[k] = strings.TrimSpace(vals.Get(k))
		}
	}
	pick := func(keys ...string) string {
		for _, k := range keys {
			if v := data[k]; v != "" && v != "<nil>" {
				return v
			}
		}
		return ""
	}
	ref, trx := pick("reference_id", "referenceId"), pick("trx_id", "transaction_id")
	if ref == "" || trx == "" || len(ref) > 100 || len(trx) > 100 {
		writeJSON(w, 400, map[string]any{"ok": false})
		return
	}
	if !s.limit.allow("callback:"+ref, 30, time.Minute) {
		writeJSON(w, 429, map[string]any{"ok": false})
		return
	}
	out, err := s.pay.Settle(r.Context(), ref, trx, "callback", string(body))
	if out == "error" {
		slog.Warn("callback: iPaymu tidak bisa dicek", "ref", ref, "err", err)
		writeJSON(w, 502, map[string]any{"ok": false})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// writeCSV menulis laporan prospek. Baris diawali BOM agar terbaca rapi di Excel.
func writeCSV(w io.Writer, rows []store.ReportRow) error {
	if _, err := w.Write([]byte("\xEF\xBB\xBF")); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"nama_usaha", "kategori", "kota", "provinsi", "website", "email_perusahaan", "telepon_kantor",
		"skor_kecocokan", "kategori_skor", "alasan_cocok", "sumber", "diverifikasi"})
	for _, x := range rows {
		_ = cw.Write([]string{safeCell(x.Name), safeCell(x.Category), safeCell(x.City), safeCell(x.Province), safeCell(x.Website),
			safeCell(x.Email), safeCell(x.Phone), fmt.Sprint(x.Score), x.Fit, safeCell(x.Evidence), safeCell(x.Sources),
			x.VerifiedAt.Format("2006-01-02")})
	}
	cw.Flush()
	return cw.Error()
}

// safeCell mencegah CSV injection (sel yang diawali = + - @ dibaca sebagai rumus).
func safeCell(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

func csvBytes(rows []store.ReportRow) []byte {
	var b bytes.Buffer
	_ = writeCSV(&b, rows)
	return b.Bytes()
}

// sendMail mengirim email tanpa memblokir respons; kegagalan dicatat.
func (s *Server) sendMail(to, subject, body string, att *mailer.Attachment) {
	if !s.mail.Enabled() {
		return
	}
	go func() {
		if err := s.mail.Send(to, subject, body, att); err != nil {
			slog.Warn("email gagal", "subject", subject, "err", err)
		}
	}()
}
