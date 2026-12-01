package server

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Ardiputra614/arve-leadgen/backend/internal/store"
)

const sessionCookie = "lg_session"

type ctxKey struct{}

func adminFrom(r *http.Request) *store.Admin {
	a, _ := r.Context().Value(ctxKey{}).(*store.Admin)
	return a
}

// admin membungkus handler: wajib sesi valid, cek Origin untuk request yang mengubah data,
// dan ownerOnly untuk aksi sensitif (harga, token, refund, pengaturan).
func (s *Server) admin(h http.HandlerFunc, ownerOnly bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && !s.sameOrigin(r) {
			writeJSON(w, 403, map[string]any{"error": "Origin tidak diizinkan."})
			return
		}
		c, err := r.Cookie(sessionCookie)
		if err != nil {
			writeJSON(w, 401, map[string]any{"error": "Silakan masuk."})
			return
		}
		a, err := s.st.AdminBySession(r.Context(), c.Value)
		if err != nil {
			fail(w, r, err)
			return
		}
		if a == nil {
			writeJSON(w, 401, map[string]any{"error": "Sesi berakhir. Silakan masuk lagi."})
			return
		}
		if ownerOnly && a.Role != "owner" {
			writeJSON(w, 403, map[string]any{"error": "Hanya pemilik yang bisa melakukan ini."})
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, a)))
	}
}

func (s *Server) sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	return o != "" && strings.EqualFold(strings.TrimRight(o, "/"), s.cfg.AppURL)
}

func (s *Server) audit(r *http.Request, action, object string, detail any) {
	actor := "admin"
	if a := adminFrom(r); a != nil {
		actor = a.Email
	}
	_ = s.st.Audit(r.Context(), actor, action, object, detail)
}

func (s *Server) adminLogin(w http.ResponseWriter, r *http.Request) {
	if !s.sameOrigin(r) {
		writeJSON(w, 403, map[string]any{"error": "Origin tidak diizinkan."})
		return
	}
	var in struct{ Email, Password string }
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))
	if !s.limit.allow("login:"+clientIP(r), 20, 15*time.Minute) || !s.limit.allow("login:"+email, 8, 15*time.Minute) {
		writeJSON(w, 429, map[string]any{"error": "Terlalu banyak percobaan. Coba lagi 15 menit lagi."})
		return
	}
	token, a, err := s.st.Login(r.Context(), email, in.Password)
	if err != nil {
		fail(w, r, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", HttpOnly: true, Secure: s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode, MaxAge: 7 * 24 * 3600}) // tanpa Domain: host-only, tidak terbawa ke arvepos.com
	_ = s.st.Audit(r.Context(), a.Email, "admin.login", "", nil)
	writeJSON(w, 200, a)
}

func (s *Server) adminLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		s.st.Logout(r.Context(), c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", HttpOnly: true, Secure: s.cfg.CookieSecure, MaxAge: -1})
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) adminMe(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, adminFrom(r)) }

func (s *Server) adminOverview(w http.ResponseWriter, r *http.Request) {
	o, err := s.st.Overview(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	o["ipaymu_mode"], o["ipaymu_ready"] = s.cfg.IpaymuEnv, s.ipay != nil
	o["email_ready"] = s.mail.Enabled()
	o["alerts"], _ = s.st.ListAlerts(r.Context(), true)
	writeJSON(w, 200, o)
}

func (s *Server) adminOrders(w http.ResponseWriter, r *http.Request) {
	list, err := s.st.ListOrders(r.Context(), r.URL.Query().Get("status"))
	respond(w, r, map[string]any{"orders": list}, err)
}

func (s *Server) adminOrder(w http.ResponseWriter, r *http.Request) {
	o, err := s.st.OrderDetail(r.Context(), r.PathValue("ref"))
	respond(w, r, o, err)
}

func (s *Server) adminApproveOrder(w http.ResponseWriter, r *http.Request) {
	ref := r.PathValue("ref")
	if err := s.st.ApproveHeldOrder(r.Context(), ref); err != nil {
		fail(w, r, err)
		return
	}
	s.audit(r, "order.approve_brief", ref, nil)
	writeJSON(w, 200, map[string]any{"ok": true, "message": "Order diloloskan. Klien bisa membayar dari link portal."})
}

func (s *Server) adminCancelOrder(w http.ResponseWriter, r *http.Request) {
	ref := r.PathValue("ref")
	if err := s.st.CancelOrder(r.Context(), ref); err != nil {
		fail(w, r, err)
		return
	}
	s.audit(r, "order.cancel", ref, nil)
	writeJSON(w, 200, map[string]any{"ok": true})
}

// adminRecheckOrder: rekonsiliasi manual satu order ke API iPaymu.
func (s *Server) adminRecheckOrder(w http.ResponseWriter, r *http.Request) {
	ref := r.PathValue("ref")
	o, err := s.st.OrderDetail(r.Context(), ref)
	if err != nil {
		fail(w, r, err)
		return
	}
	trx, _ := o["provider_trx_id"].(string)
	out := s.reconcileOne(r.Context(), ref, trx, "reconcile")
	s.audit(r, "order.recheck", ref, map[string]any{"outcome": out})
	writeJSON(w, 200, map[string]any{"outcome": out})
}

func (s *Server) adminRefundOrder(w http.ResponseWriter, r *http.Request) {
	var in struct{ Note string }
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	if len(strings.TrimSpace(in.Note)) < 5 {
		writeJSON(w, 400, map[string]any{"error": "Tulis catatan refund (minimal 5 karakter)."})
		return
	}
	ref := r.PathValue("ref")
	if err := s.st.MarkRefunded(r.Context(), ref, in.Note); err != nil {
		fail(w, r, err)
		return
	}
	s.audit(r, "order.refund", ref, map[string]any{"note": in.Note})
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) adminCampaigns(w http.ResponseWriter, r *http.Request) {
	list, err := s.st.ListCampaigns(r.Context())
	respond(w, r, map[string]any{"campaigns": list}, err)
}

func (s *Server) adminCampaign(w http.ResponseWriter, r *http.Request) {
	c, err := s.st.CampaignDetail(r.Context(), r.PathValue("id"))
	respond(w, r, c, err)
}

func (s *Server) adminDeliver(w http.ResponseWriter, r *http.Request) {
	var in struct{ Force bool }
	_ = readJSON(r, &in)
	d, err := s.deliver(r.Context(), r.PathValue("id"), in.Force)
	if err != nil {
		fail(w, r, err)
		return
	}
	s.audit(r, "campaign.deliver", r.PathValue("id"), map[string]any{"count": d.Count, "force": in.Force})
	writeJSON(w, 200, map[string]any{"ok": true, "count": d.Count})
}

func (s *Server) adminPause(w http.ResponseWriter, r *http.Request) {
	err := s.st.SetCampaignPaused(r.Context(), r.PathValue("id"), true, "manual")
	if err == nil {
		s.audit(r, "campaign.pause", r.PathValue("id"), nil)
	}
	respond(w, r, map[string]any{"ok": true}, err)
}

func (s *Server) adminResume(w http.ResponseWriter, r *http.Request) {
	err := s.st.SetCampaignPaused(r.Context(), r.PathValue("id"), false, "")
	if err == nil {
		s.audit(r, "campaign.resume", r.PathValue("id"), nil)
	}
	respond(w, r, map[string]any{"ok": true}, err)
}

func (s *Server) adminProspects(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	res, err := s.st.ListProspects(r.Context(), store.ProspectFilter{CampaignID: q.Get("campaign"), Status: q.Get("status"), Search: q.Get("q"), Page: page})
	respond(w, r, res, err)
}

func (s *Server) adminProspectStatus(w http.ResponseWriter, r *http.Request) {
	var in struct{ Status, Reason string }
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	campID, err := s.st.SetProspectStatus(r.Context(), r.PathValue("id"), in.Status, strings.TrimSpace(in.Reason))
	if err != nil {
		fail(w, r, err)
		return
	}
	s.audit(r, "prospect.qc_"+in.Status, r.PathValue("id"), map[string]any{"reason": in.Reason})
	writeJSON(w, 200, map[string]any{"ok": true, "campaign_id": campID})
}

func (s *Server) adminAlerts(w http.ResponseWriter, r *http.Request) {
	list, err := s.st.ListAlerts(r.Context(), r.URL.Query().Get("all") != "1")
	respond(w, r, map[string]any{"alerts": list}, err)
}

func (s *Server) adminResolveAlert(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	err := s.st.ResolveAlert(r.Context(), id)
	if err == nil {
		s.audit(r, "alert.resolve", r.PathValue("id"), nil)
	}
	respond(w, r, map[string]any{"ok": true}, err)
}

var settingKeys = map[string]bool{"autonomy_level": true, "daily_job_limit": true, "job_timeout_minutes": true,
	"max_jobs_per_campaign": true, "exclusivity_days": true, "niche": true}

func (s *Server) adminSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pk, err := s.st.Packages(ctx, false)
	if err != nil {
		fail(w, r, err)
		return
	}
	tokens, err := s.st.ListAgentTokens(ctx)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"autonomy_level": s.st.SettingString(ctx, "autonomy_level", "calibration"), "niche": s.st.SettingString(ctx, "niche", ""),
		"daily_job_limit": s.st.SettingInt(ctx, "daily_job_limit", 6), "job_timeout_minutes": s.st.SettingInt(ctx, "job_timeout_minutes", 60),
		"max_jobs_per_campaign": s.st.SettingInt(ctx, "max_jobs_per_campaign", 4), "exclusivity_days": s.st.SettingInt(ctx, "exclusivity_days", 90),
		"packages": pk, "agent_tokens": tokens, "ipaymu_mode": s.cfg.IpaymuEnv, "ipaymu_ready": s.ipay != nil,
		"callback_url": s.cfg.AppURL + "/api/v1/payments/ipaymu/callback", "mcp_url": s.cfg.AppURL + "/mcp",
		"email_ready": s.mail.Enabled(), "telegram_ready": s.cfg.TelegramToken != "" && s.cfg.TelegramChatID != "",
	})
}

func (s *Server) adminUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var in map[string]any
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	for k, v := range in {
		if !settingKeys[k] {
			writeJSON(w, 400, map[string]any{"error": "Pengaturan tidak dikenal: " + k})
			return
		}
		if k == "autonomy_level" {
			lv, _ := v.(string)
			if lv != "calibration" && lv != "semi" && lv != "autonomous" {
				writeJSON(w, 400, map[string]any{"error": "Tingkat otonomi: calibration, semi, atau autonomous."})
				return
			}
		} else if k != "niche" {
			n, ok := v.(float64)
			if !ok || n < 1 || n > 1000 {
				writeJSON(w, 400, map[string]any{"error": "Nilai " + k + " harus angka 1–1000."})
				return
			}
			v = int(n)
		}
		if err := s.st.SetSetting(r.Context(), k, v); err != nil {
			fail(w, r, err)
			return
		}
	}
	s.audit(r, "settings.update", "", in)
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) adminUpdatePackage(w http.ResponseWriter, r *http.Request) {
	var p store.Package
	if err := readJSON(r, &p); err != nil {
		fail(w, r, err)
		return
	}
	p.ID = r.PathValue("id")
	if err := s.st.UpdatePackage(r.Context(), p); err != nil {
		fail(w, r, err)
		return
	}
	s.audit(r, "package.update", p.ID, p)
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) adminCreateToken(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name string }
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	t, err := s.st.CreateAgentToken(r.Context(), in.Name)
	if err != nil {
		fail(w, r, err)
		return
	}
	s.audit(r, "agent_token.create", in.Name, nil)
	writeJSON(w, 201, map[string]any{"token": t, "message": "Salin sekarang. Token tidak ditampilkan lagi."})
}

func (s *Server) adminRevokeToken(w http.ResponseWriter, r *http.Request) {
	err := s.st.RevokeAgentToken(r.Context(), r.PathValue("id"))
	if err == nil {
		s.audit(r, "agent_token.revoke", r.PathValue("id"), nil)
	}
	respond(w, r, map[string]any{"ok": true}, err)
}

func (s *Server) adminSuppression(w http.ResponseWriter, r *http.Request) {
	list, err := s.st.SuppressionStats(r.Context())
	respond(w, r, map[string]any{"items": list}, err)
}

func (s *Server) adminAddSuppression(w http.ResponseWriter, r *http.Request) {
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
	n, err := s.st.OptOut(r.Context(), in.BusinessName, in.City, in.Website, in.Reason)
	if err == nil {
		s.audit(r, "suppression.add", "", map[string]any{"removed": n, "reason": in.Reason})
	}
	respond(w, r, map[string]any{"ok": true, "removed": n}, err)
}

func (s *Server) adminAudit(w http.ResponseWriter, r *http.Request) {
	list, err := s.st.ListAudit(r.Context(), 200)
	respond(w, r, map[string]any{"items": list}, err)
}

func respond(w http.ResponseWriter, r *http.Request, v any, err error) {
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, 200, v)
}
