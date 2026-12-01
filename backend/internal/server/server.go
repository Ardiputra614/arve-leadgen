// Package server berisi HTTP API (portal publik, admin, callback iPaymu, MCP) dan penjadwal.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Ardiputra614/arve-leadgen/backend/internal/config"
	"github.com/Ardiputra614/arve-leadgen/backend/internal/ipaymu"
	"github.com/Ardiputra614/arve-leadgen/backend/internal/mailer"
	"github.com/Ardiputra614/arve-leadgen/backend/internal/mcp"
	"github.com/Ardiputra614/arve-leadgen/backend/internal/notify"
	"github.com/Ardiputra614/arve-leadgen/backend/internal/payments"
	"github.com/Ardiputra614/arve-leadgen/backend/internal/store"
)

type Server struct {
	cfg    *config.Config
	st     *store.Store
	ipay   *ipaymu.Client
	pay    *payments.Service
	notify notify.Notifier
	mail   mailer.Mailer
	limit  *limiter
	mux    *http.ServeMux
}

func New(cfg *config.Config, st *store.Store) *Server {
	s := &Server{cfg: cfg, st: st, notify: notify.New(cfg.TelegramToken, cfg.TelegramChatID),
		mail:  &mailer.SMTP{Host: cfg.SMTPHost, Port: cfg.SMTPPort, User: cfg.SMTPUser, Pass: cfg.SMTPPass, From: cfg.MailFrom},
		limit: newLimiter(), mux: http.NewServeMux()}
	if cfg.IpaymuReady() {
		s.ipay = ipaymu.New(cfg.IpaymuVA, cfg.IpaymuAPIKey, cfg.IpaymuBaseURL)
	}
	s.pay = &payments.Service{Repo: st, Checker: s, OnPaid: s.onPaid, OnReview: s.onPaymentReview}
	s.routes()
	return s
}

// CheckTransaction membuat Server memenuhi payments.Checker (iPaymu bisa belum dikonfigurasi).
func (s *Server) CheckTransaction(ctx context.Context, trx string) (ipaymu.Status, error) {
	if s.ipay == nil {
		return ipaymu.Status{}, ipaymu.ErrNotConfigured
	}
	return s.ipay.CheckTransaction(ctx, trx)
}

func (s *Server) routes() {
	m := s.mux
	// Publik / portal klien
	m.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]any{"ok": true}) })
	m.HandleFunc("GET /api/v1/public/packages", s.publicPackages)
	m.HandleFunc("POST /api/v1/public/orders", s.publicCreateOrder)
	m.HandleFunc("POST /api/v1/public/optout", s.publicOptOut)
	m.HandleFunc("GET /api/v1/portal/orders/{ref}", s.portalOrder)
	m.HandleFunc("POST /api/v1/portal/orders/{ref}/pay", s.portalPay)
	m.HandleFunc("GET /api/v1/portal/orders/{ref}/prospects", s.portalProspects)
	m.HandleFunc("GET /api/v1/portal/orders/{ref}/report.csv", s.portalCSV)
	m.HandleFunc("POST /api/v1/portal/orders/{ref}/prospects/{id}/report", s.portalReport)
	// iPaymu
	m.HandleFunc("POST /api/v1/payments/ipaymu/callback", s.ipaymuCallback)
	// Admin
	m.HandleFunc("POST /api/v1/admin/login", s.adminLogin)
	m.HandleFunc("POST /api/v1/admin/logout", s.admin(s.adminLogout, false))
	m.HandleFunc("GET /api/v1/admin/me", s.admin(s.adminMe, false))
	m.HandleFunc("GET /api/v1/admin/overview", s.admin(s.adminOverview, false))
	m.HandleFunc("GET /api/v1/admin/orders", s.admin(s.adminOrders, false))
	m.HandleFunc("GET /api/v1/admin/orders/{ref}", s.admin(s.adminOrder, false))
	m.HandleFunc("POST /api/v1/admin/orders/{ref}/approve", s.admin(s.adminApproveOrder, false))
	m.HandleFunc("POST /api/v1/admin/orders/{ref}/cancel", s.admin(s.adminCancelOrder, false))
	m.HandleFunc("POST /api/v1/admin/orders/{ref}/recheck", s.admin(s.adminRecheckOrder, false))
	m.HandleFunc("POST /api/v1/admin/orders/{ref}/refund", s.admin(s.adminRefundOrder, true))
	m.HandleFunc("GET /api/v1/admin/campaigns", s.admin(s.adminCampaigns, false))
	m.HandleFunc("GET /api/v1/admin/campaigns/{id}", s.admin(s.adminCampaign, false))
	m.HandleFunc("POST /api/v1/admin/campaigns/{id}/deliver", s.admin(s.adminDeliver, false))
	m.HandleFunc("POST /api/v1/admin/campaigns/{id}/pause", s.admin(s.adminPause, false))
	m.HandleFunc("POST /api/v1/admin/campaigns/{id}/resume", s.admin(s.adminResume, false))
	m.HandleFunc("GET /api/v1/admin/prospects", s.admin(s.adminProspects, false))
	m.HandleFunc("POST /api/v1/admin/prospects/{id}/status", s.admin(s.adminProspectStatus, false))
	m.HandleFunc("GET /api/v1/admin/alerts", s.admin(s.adminAlerts, false))
	m.HandleFunc("POST /api/v1/admin/alerts/{id}/resolve", s.admin(s.adminResolveAlert, false))
	m.HandleFunc("GET /api/v1/admin/settings", s.admin(s.adminSettings, false))
	m.HandleFunc("PUT /api/v1/admin/settings", s.admin(s.adminUpdateSettings, true))
	m.HandleFunc("PUT /api/v1/admin/packages/{id}", s.admin(s.adminUpdatePackage, true))
	m.HandleFunc("POST /api/v1/admin/agent-tokens", s.admin(s.adminCreateToken, true))
	m.HandleFunc("POST /api/v1/admin/agent-tokens/{id}/revoke", s.admin(s.adminRevokeToken, true))
	m.HandleFunc("GET /api/v1/admin/suppression", s.admin(s.adminSuppression, false))
	m.HandleFunc("POST /api/v1/admin/suppression", s.admin(s.adminAddSuppression, false))
	m.HandleFunc("GET /api/v1/admin/audit", s.admin(s.adminAudit, false))
	// Agent (MCP Streamable HTTP)
	m.Handle("/mcp", &mcp.Server{B: &agentBackend{s}})
	// Frontend statis (opsional; di produksi biasanya disajikan Nginx)
	if s.cfg.StaticDir != "" {
		m.Handle("/", spa(s.cfg.StaticDir))
	}
}

func (s *Server) Handler() http.Handler {
	return securityHeaders(http.MaxBytesHandler(s.mux, 2<<20))
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

// spa menyajikan file build frontend; path yang tidak ada jatuh ke index.html.
func spa(dir string) http.Handler {
	fs := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := filepath.Join(dir, filepath.Clean("/"+r.URL.Path))
		if st, err := os.Stat(p); err != nil || st.IsDir() {
			http.ServeFile(w, r, filepath.Join(dir, "index.html"))
			return
		}
		fs.ServeHTTP(w, r)
	})
}

// ---------- helper ----------

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 256<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return store.UserError("Data yang dikirim tidak valid.")
	}
	return nil
}

// fail menulis error: pesan UserError ditampilkan, error lain dicatat dan disamarkan.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	var ue store.UserError
	var ie *ipaymu.Error
	switch {
	case errors.As(err, &ue):
		writeJSON(w, 400, map[string]any{"error": ue.Error()})
	case errors.Is(err, store.ErrNotFound):
		writeJSON(w, 404, map[string]any{"error": "Tidak ditemukan."})
	case errors.As(err, &ie):
		slog.Warn("iPaymu", "path", r.URL.Path, "err", err)
		writeJSON(w, 502, map[string]any{"error": "Pembayaran: " + ie.Msg})
	case errors.Is(err, ipaymu.ErrNotConfigured):
		writeJSON(w, 503, map[string]any{"error": "Pembayaran belum aktif. Hubungi kami."})
	default:
		slog.Error("server", "path", r.URL.Path, "err", err)
		writeJSON(w, 500, map[string]any{"error": "Terjadi kesalahan. Coba lagi."})
	}
}

func clientIP(r *http.Request) string {
	// API di-bind ke localhost di belakang Nginx: X-Real-IP diset Nginx.
	if ip := strings.TrimSpace(r.Header.Get("X-Real-IP")); ip != "" {
		return ip
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}

type limiter struct {
	mu sync.Mutex
	m  map[string]*bucket
}

type bucket struct {
	n     int
	reset time.Time
}

func newLimiter() *limiter { return &limiter{m: map[string]*bucket{}} }

// allow: maksimal n kejadian per jendela waktu untuk satu kunci.
func (l *limiter) allow(key string, n int, window time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if len(l.m) > 50_000 {
		for k, b := range l.m {
			if now.After(b.reset) {
				delete(l.m, k)
			}
		}
	}
	b := l.m[key]
	if b == nil || now.After(b.reset) {
		b = &bucket{reset: now.Add(window)}
		l.m[key] = b
	}
	b.n++
	return b.n <= n
}
