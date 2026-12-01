package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Ardiputra614/arve-leadgen/backend/internal/qc"
)

const (
	MaxJobAttempts  = 3
	GuaranteeWindow = 14 * 24 * time.Hour
)

// ClaimJob memberi satu job ke agent. Hanya satu job berjalan dalam satu waktu (dijaga juga oleh indeks unik).
func (s *Store) ClaimJob(ctx context.Context, agent string) (map[string]any, error) {
	limit := s.SettingInt(ctx, "daily_job_limit", 6)
	timeout := s.SettingInt(ctx, "job_timeout_minutes", 60)
	var out map[string]any
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var running, today int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE status='running'),
			count(*) FILTER (WHERE claimed_at >= date_trunc('day', now() AT TIME ZONE 'Asia/Jakarta') AT TIME ZONE 'Asia/Jakarta') FROM jobs`).Scan(&running, &today); err != nil {
			return err
		}
		if running > 0 || today >= limit {
			return nil
		}
		var jobID, kind, campID, cities, types, brief string
		var target int
		var deadline time.Time
		err := tx.QueryRowContext(ctx, `SELECT j.id, j.kind, j.target, c.id, c.cities::text, c.business_types::text, o.brief::text, c.deadline
			FROM jobs j JOIN campaigns c ON c.id=j.campaign_id JOIN orders o ON o.id=c.order_id
			WHERE j.status='queued' AND c.status='running' ORDER BY j.created_at LIMIT 1 FOR UPDATE OF j SKIP LOCKED`).
			Scan(&jobID, &kind, &target, &campID, &cities, &types, &brief, &deadline)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE jobs SET status='running', attempts=attempts+1, claimed_at=now(), heartbeat_at=now(), error='' WHERE id=$1`, jobID); err != nil {
			return err
		}
		known, err := stringsQuery(ctx, tx, `SELECT p.domain_norm FROM campaign_prospects cp JOIN prospects p ON p.id=cp.prospect_id
			WHERE cp.campaign_id=$1 AND p.domain_norm IS NOT NULL LIMIT 1000`, campID)
		if err != nil {
			return err
		}
		var b qc.OrderBrief
		_ = json.Unmarshal([]byte(brief), &b)
		out = map[string]any{
			"job_id": jobID, "kind": kind, "target": target, "deadline": deadline, "timeout_minutes": timeout,
			"brief": map[string]any{"product": b.Product, "business_types": json.RawMessage(types), "cities": json.RawMessage(cities),
				"icp": b.ICP, "exclusions": b.Exclusions},
			"known_domains": known,
			"rules":         "Hanya data perusahaan dari sumber publik. Tanpa kontak pribadi. Setiap kriteria wajib punya bukti. Jangan menghubungi prospek.",
		}
		return nil
	})
	if err == nil && out != nil {
		_ = s.Audit(ctx, agent, "job.claim", out["job_id"].(string), nil)
	}
	return out, err
}

func (s *Store) runningJob(ctx context.Context, jobID string) (campID string, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT campaign_id FROM jobs WHERE id=$1 AND status='running'`, jobID).Scan(&campID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", UserError("Job tidak ditemukan atau tidak sedang berjalan.")
	}
	return campID, err
}

func (s *Store) Heartbeat(ctx context.Context, agent, jobID, note string) error {
	if _, err := s.runningJob(ctx, jobID); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE jobs SET heartbeat_at=now(), summary=CASE WHEN $2='' THEN summary ELSE left($2, 500) END WHERE id=$1`, jobID, note)
	return err
}

type SubmitItem struct {
	Name   string `json:"name"`
	Result string `json:"result"` // approved | needs_review | rejected | duplicate | suppressed | exclusive
	Reason string `json:"reason,omitempty"`
	Score  int    `json:"score"`
}

// SubmitProspects menjalankan suppression, QC otomatis, eksklusivitas, lalu menyimpan yang lolos.
// Prospek yang ditolak tidak disimpan (minimisasi data); hanya hitungannya yang dikembalikan.
func (s *Store) SubmitProspects(ctx context.Context, agent, jobID string, items []qc.Input) (map[string]any, error) {
	campID, err := s.runningJob(ctx, jobID)
	if err != nil {
		return nil, err
	}
	var citiesRaw, niche string
	if err := s.DB.QueryRowContext(ctx, `SELECT cities::text, niche FROM campaigns WHERE id=$1`, campID).Scan(&citiesRaw, &niche); err != nil {
		return nil, err
	}
	var cities []string
	_ = json.Unmarshal([]byte(citiesRaw), &cities)
	exDays := s.SettingInt(ctx, "exclusivity_days", 90)
	now := s.Now()
	counts := map[string]int{}
	var results []SubmitItem
	for _, in := range items {
		d := qc.Evaluate(in, qc.Brief{Cities: cities}, now)
		c := d.Clean
		item := SubmitItem{Name: c.Name, Score: d.Score, Reason: d.Reason}
		domain := qc.Domain(c.Website)
		suppressed, err := s.isSuppressed(ctx, qc.SuppressionHashes(c.Name, c.City, c.Website))
		if err != nil {
			return nil, err
		}
		switch {
		case suppressed:
			item.Result, item.Reason = "suppressed", ""
		case d.Status == "rejected":
			item.Result = "rejected"
		default:
			exclusive, err := s.takenElsewhere(ctx, campID, niche, domain, qc.NormName(c.Name), qc.NormCity(c.City), exDays)
			if err != nil {
				return nil, err
			}
			if exclusive {
				item.Result, item.Reason = "exclusive", ""
				break
			}
			inserted, err := s.saveProspect(ctx, campID, jobID, d, domain)
			if err != nil {
				return nil, err
			}
			if !inserted {
				item.Result, item.Reason = "duplicate", ""
				break
			}
			item.Result = d.Status
			if d.Status == "needs_review" {
				s.Alert(ctx, "prospect_review", fmt.Sprintf("Prospek %q ditahan: %s", c.Name, d.Reason), campID)
			}
		}
		counts[item.Result]++
		results = append(results, item)
	}
	_, _ = s.DB.ExecContext(ctx, `UPDATE jobs SET heartbeat_at=now() WHERE id=$1`, jobID)
	var approved, needed int
	_ = s.DB.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM campaign_prospects WHERE campaign_id=$1 AND status='approved'), `+neededSQL+` FROM campaigns c WHERE c.id=$1`, campID).Scan(&approved, &needed)
	_ = s.Audit(ctx, agent, "prospects.submit", jobID, counts)
	return map[string]any{"counts": counts, "results": results, "approved_waiting": approved, "still_needed": max(needed-approved, 0)}, nil
}

// neededSQL: kuota dikurangi prospek terkirim yang tidak dilaporkan salah.
const neededSQL = `(c.quota - (SELECT count(*) FROM campaign_prospects WHERE campaign_id=c.id AND status='delivered' AND reported_at IS NULL))`

func (s *Store) isSuppressed(ctx context.Context, hashes []string) (bool, error) {
	for _, h := range hashes {
		var ok bool
		if err := s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM suppression WHERE hash=$1)`, h).Scan(&ok); err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

func (s *Store) takenElsewhere(ctx context.Context, campID, niche, domain, name, city string, days int) (bool, error) {
	var ok bool
	err := s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM campaign_prospects cp JOIN campaigns c ON c.id=cp.campaign_id JOIN prospects p ON p.id=cp.prospect_id
		WHERE cp.campaign_id <> $1 AND c.niche=$2 AND cp.status IN ('approved','delivered') AND cp.created_at > now() - make_interval(days => $3)
		AND ((p.domain_norm IS NOT NULL AND p.domain_norm=NULLIF($4,'')) OR (p.name_norm=$5 AND p.city_norm=$6)))`,
		campID, niche, days, domain, name, city).Scan(&ok)
	return ok, err
}

func (s *Store) saveProspect(ctx context.Context, campID, jobID string, d qc.Decision, domain string) (bool, error) {
	c := d.Clean
	inserted := false
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var pid string
		var dom any
		if domain != "" {
			dom = domain
		}
		q := `INSERT INTO prospects (name, name_norm, category, city, city_norm, province, website, domain_norm, company_email, company_phone)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) `
		if domain != "" {
			q += `ON CONFLICT (domain_norm) WHERE domain_norm IS NOT NULL DO UPDATE SET `
		} else {
			q += `ON CONFLICT (name_norm, city_norm) WHERE domain_norm IS NULL DO UPDATE SET `
		}
		q += `category=EXCLUDED.category, company_email=COALESCE(NULLIF(EXCLUDED.company_email,''), prospects.company_email),
			company_phone=COALESCE(NULLIF(EXCLUDED.company_phone,''), prospects.company_phone) RETURNING id`
		if err := tx.QueryRowContext(ctx, q, c.Name, qc.NormName(c.Name), c.Category, c.City, qc.NormCity(c.City), c.Province,
			c.Website, dom, c.CompanyEmail, c.CompanyPhone).Scan(&pid); err != nil {
			return err
		}
		for _, src := range c.Sources {
			if _, err := tx.ExecContext(ctx, `INSERT INTO prospect_sources (prospect_id, url, evidence, verified_at) VALUES ($1,$2,$3,$4)
				ON CONFLICT (prospect_id, url) DO UPDATE SET evidence=EXCLUDED.evidence, verified_at=EXCLUDED.verified_at`, pid, src.URL, src.Evidence, src.VerifiedAt); err != nil {
				return err
			}
		}
		r, err := tx.ExecContext(ctx, `INSERT INTO campaign_prospects (campaign_id, prospect_id, job_id, score, criteria, status, qc_reason)
			VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (campaign_id, prospect_id) DO NOTHING`, campID, pid, jobID, d.Score, jsonText(d.Criteria), d.Status, d.Reason)
		if err != nil {
			return err
		}
		n, _ := r.RowsAffected()
		inserted = n == 1
		return nil
	})
	return inserted, err
}

type JobResult struct {
	CampaignID     string
	CampaignStatus string // running | awaiting_delivery | paused
	Approved       int
	Needed         int
	NextJob        bool
}

// CompleteJob menutup job dan memutuskan langkah campaign berikutnya.
func (s *Store) CompleteJob(ctx context.Context, agent, jobID, summary string) (*JobResult, error) {
	campID, err := s.runningJob(ctx, jobID)
	if err != nil {
		return nil, err
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE jobs SET status='done', finished_at=now(), summary=left($2, 1000) WHERE id=$1`, jobID, summary); err != nil {
		return nil, err
	}
	_ = s.Audit(ctx, agent, "job.complete", jobID, map[string]any{"summary": summary})
	return s.advanceCampaign(ctx, campID)
}

// FailJob: job dicoba ulang sampai MaxJobAttempts, setelah itu gagal dan pemilik diberi tahu.
func (s *Store) FailJob(ctx context.Context, agent, jobID, reason string) (*JobResult, error) {
	campID, err := s.runningJob(ctx, jobID)
	if err != nil {
		return nil, err
	}
	return s.failOrRetry(ctx, agent, jobID, campID, reason)
}

func (s *Store) failOrRetry(ctx context.Context, actor, jobID, campID, reason string) (*JobResult, error) {
	var attempts int
	if err := s.DB.QueryRowContext(ctx, `SELECT attempts FROM jobs WHERE id=$1`, jobID).Scan(&attempts); err != nil {
		return nil, err
	}
	_ = s.Audit(ctx, actor, "job.fail", jobID, map[string]any{"reason": reason, "attempts": attempts})
	if attempts < MaxJobAttempts {
		_, err := s.DB.ExecContext(ctx, `UPDATE jobs SET status='queued', claimed_at=NULL, error=left($2, 500) WHERE id=$1`, jobID, reason)
		return &JobResult{CampaignID: campID, CampaignStatus: "running", NextJob: true}, err
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE jobs SET status='failed', finished_at=now(), error=left($2, 500) WHERE id=$1`, jobID, reason); err != nil {
		return nil, err
	}
	s.Alert(ctx, "job_failed", fmt.Sprintf("Job gagal %d kali: %s", attempts, reason), campID)
	return s.advanceCampaign(ctx, campID)
}

// advanceCampaign: kuota terpenuhi -> siap kirim; kurang -> job lanjutan; batas job habis -> jeda + alert.
func (s *Store) advanceCampaign(ctx context.Context, campID string) (*JobResult, error) {
	maxJobs := s.SettingInt(ctx, "max_jobs_per_campaign", 4)
	r := &JobResult{CampaignID: campID}
	var status string
	var jobs, open int
	err := s.DB.QueryRowContext(ctx, `SELECT c.status, (SELECT count(*) FROM campaign_prospects WHERE campaign_id=c.id AND status='approved'), `+neededSQL+`,
		(SELECT count(*) FROM jobs WHERE campaign_id=c.id), (SELECT count(*) FROM jobs WHERE campaign_id=c.id AND status IN ('queued','running'))
		FROM campaigns c WHERE c.id=$1`, campID).Scan(&status, &r.Approved, &r.Needed, &jobs, &open)
	if err != nil {
		return nil, err
	}
	r.CampaignStatus = status
	if status != "running" || open > 0 {
		return r, nil
	}
	switch {
	case r.Needed <= 0 || r.Approved >= r.Needed:
		_, err = s.DB.ExecContext(ctx, `UPDATE campaigns SET status='awaiting_delivery' WHERE id=$1 AND status='running'`, campID)
		r.CampaignStatus = "awaiting_delivery"
	case jobs < maxJobs:
		_, err = s.DB.ExecContext(ctx, `INSERT INTO jobs (campaign_id, target) VALUES ($1,$2)`, campID, overfetch(r.Needed-r.Approved))
		r.NextJob = true
	default:
		_, err = s.DB.ExecContext(ctx, `UPDATE campaigns SET status='paused', pause_reason='quota_not_met' WHERE id=$1`, campID)
		r.CampaignStatus = "paused"
		s.Alert(ctx, "quota_not_met", fmt.Sprintf("Kuota belum tercapai setelah %d job (%d dari %d).", jobs, r.Approved, r.Needed), campID)
	}
	return r, err
}

// TimeoutJobs memperlakukan job tanpa heartbeat terlalu lama sebagai gagal.
func (s *Store) TimeoutJobs(ctx context.Context) error {
	timeout := s.SettingInt(ctx, "job_timeout_minutes", 60)
	rows, err := s.DB.QueryContext(ctx, `SELECT id, campaign_id FROM jobs WHERE status='running' AND heartbeat_at < now() - make_interval(mins => $1)`, timeout*2)
	if err != nil {
		return err
	}
	type jc struct{ job, camp string }
	var list []jc
	for rows.Next() {
		var x jc
		if err := rows.Scan(&x.job, &x.camp); err != nil {
			rows.Close()
			return err
		}
		list = append(list, x)
	}
	rows.Close()
	for _, x := range list {
		if _, err := s.failOrRetry(ctx, "system", x.job, x.camp, "tidak ada heartbeat"); err != nil {
			return err
		}
	}
	return nil
}

type Delivery struct {
	ID, CampaignID, Reference, Company, ContactName, Email string
	Count                                                  int
}

// Deliver menandai prospek Approved terbaik sebagai terkirim (sebanyak yang masih dibutuhkan).
func (s *Store) Deliver(ctx context.Context, campID string, force bool) (*Delivery, error) {
	var d Delivery
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var status string
		var needed int
		err := tx.QueryRowContext(ctx, `SELECT c.status, `+neededSQL+`, o.reference, cl.company, cl.contact_name, cl.email
			FROM campaigns c JOIN orders o ON o.id=c.order_id JOIN clients cl ON cl.id=c.client_id WHERE c.id=$1 FOR UPDATE OF c`, campID).
			Scan(&status, &needed, &d.Reference, &d.Company, &d.ContactName, &d.Email)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if status != "awaiting_delivery" && !(force && (status == "running" || status == "paused")) {
			return UserError("Campaign belum siap dikirim.")
		}
		if needed <= 0 {
			return UserError("Tidak ada prospek yang perlu dikirim.")
		}
		if err := tx.QueryRowContext(ctx, `INSERT INTO deliveries (campaign_id, count) VALUES ($1, 0) RETURNING id`, campID).Scan(&d.ID); err != nil {
			return err
		}
		r, err := tx.ExecContext(ctx, `UPDATE campaign_prospects SET status='delivered', delivery_id=$2 WHERE id IN (
			SELECT id FROM campaign_prospects WHERE campaign_id=$1 AND status='approved' ORDER BY score DESC, created_at LIMIT $3)`, campID, d.ID, needed)
		if err != nil {
			return err
		}
		n, _ := r.RowsAffected()
		if n == 0 {
			return UserError("Belum ada prospek Approved untuk dikirim.")
		}
		d.Count, d.CampaignID = int(n), campID
		if _, err := tx.ExecContext(ctx, `UPDATE deliveries SET count=$2 WHERE id=$1`, d.ID, n); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE campaigns SET status='delivered', delivered_at=now(), pause_reason='' WHERE id=$1`, campID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func (s *Store) SetDeliveryEmailStatus(ctx context.Context, id, status string) {
	_, _ = s.DB.ExecContext(ctx, `UPDATE deliveries SET email_status=$2 WHERE id=$1`, id, status)
}

// AwaitingDelivery: campaign yang siap dikirim (dipakai penjadwal untuk mode semi-otonom/otonom).
func (s *Store) AwaitingDelivery(ctx context.Context) ([]string, error) {
	return stringsQuery(ctx, s.DB, `SELECT id FROM campaigns WHERE status='awaiting_delivery' ORDER BY created_at`)
}

type ReportRow struct {
	ID, Name, Category, City, Province, Website, Email, Phone, Fit, Evidence, Sources string
	Score                                                                             int
	VerifiedAt                                                                        time.Time
	Reported                                                                          bool
}

// ReportRows mengembalikan prospek terkirim untuk satu order (atau satu delivery bila deliveryID diisi).
func (s *Store) ReportRows(ctx context.Context, orderID, deliveryID string) ([]ReportRow, error) {
	q := `SELECT cp.id, p.name, p.category, p.city, p.province, p.website, p.company_email, p.company_phone, cp.score, cp.criteria::text,
			cp.reported_at IS NOT NULL,
			COALESCE((SELECT string_agg(url, ' ' ORDER BY id) FROM prospect_sources WHERE prospect_id=p.id), ''),
			COALESCE((SELECT max(verified_at) FROM prospect_sources WHERE prospect_id=p.id), cp.created_at)
		FROM campaign_prospects cp JOIN prospects p ON p.id=cp.prospect_id JOIN campaigns c ON c.id=cp.campaign_id
		WHERE c.order_id=$1 AND cp.status='delivered'`
	args := []any{orderID}
	if deliveryID != "" {
		q += ` AND cp.delivery_id=$2`
		args = append(args, deliveryID)
	}
	rows, err := s.DB.QueryContext(ctx, q+` ORDER BY cp.score DESC, p.name`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ReportRow
	for rows.Next() {
		var r ReportRow
		var crit string
		if err := rows.Scan(&r.ID, &r.Name, &r.Category, &r.City, &r.Province, &r.Website, &r.Email, &r.Phone, &r.Score, &crit, &r.Reported, &r.Sources, &r.VerifiedAt); err != nil {
			return nil, err
		}
		var cs []qc.CriterionResult
		_ = json.Unmarshal([]byte(crit), &cs)
		var ev []string
		for _, c := range cs {
			if (c.Key == "business_type" || c.Key == "product_need") && c.Evidence != "" {
				ev = append(ev, c.Evidence)
			}
		}
		r.Evidence = strings.Join(ev, " · ")
		r.Fit = "Potential"
		if r.Score >= qc.HighFit {
			r.Fit = "High Fit"
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ReportProspect: klaim garansi dari klien. Membuka lagi campaign dan meminta pengganti.
func (s *Store) ReportProspect(ctx context.Context, orderID, cpID, note string) error {
	note = strings.TrimSpace(note)
	if len(note) < 5 || len(note) > 500 {
		return UserError("Jelaskan masalahnya (5–500 karakter).")
	}
	var campID string
	err := s.tx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `UPDATE campaign_prospects cp SET reported_at=now(), report_note=$3
			FROM campaigns c WHERE cp.id=$2 AND cp.campaign_id=c.id AND c.order_id=$1 AND cp.status='delivered' AND cp.reported_at IS NULL
			AND c.delivered_at > now() - make_interval(days => 14) RETURNING c.id`, orderID, cpID, note).Scan(&campID)
		if errors.Is(err, sql.ErrNoRows) {
			return UserError("Prospek tidak bisa dilaporkan (sudah dilaporkan atau lewat 14 hari).")
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE campaigns SET status='running' WHERE id=$1 AND status='delivered'`, campID)
		return err
	})
	if err != nil {
		return err
	}
	var reported, delivered int
	_ = s.DB.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE reported_at IS NOT NULL), count(*) FROM campaign_prospects WHERE campaign_id=$1 AND status='delivered'`, campID).Scan(&reported, &delivered)
	if delivered > 0 && reported*10 > delivered {
		_, _ = s.DB.ExecContext(ctx, `UPDATE campaigns SET status='paused', pause_reason='too_many_reports' WHERE id=$1`, campID)
		s.Alert(ctx, "guarantee_claims", fmt.Sprintf("Klaim garansi %d dari %d prospek (>10%%). Campaign dijeda.", reported, delivered), campID)
		return nil
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO jobs (campaign_id, kind, target) SELECT $1, 'replacement', 3
		WHERE NOT EXISTS (SELECT 1 FROM jobs WHERE campaign_id=$1 AND status IN ('queued','running'))`, campID)
	return err
}

// OptOut memproses permintaan hapus data dari pemilik bisnis: masuk suppression dan data dihapus.
func (s *Store) OptOut(ctx context.Context, name, city, website, reason string) (int, error) {
	hashes := qc.SuppressionHashes(name, city, website)
	if len(hashes) == 0 {
		return 0, UserError("Isi nama usaha atau website.")
	}
	removed := 0
	err := s.tx(ctx, func(tx *sql.Tx) error {
		for _, h := range hashes {
			kind := "name_city"
			if qc.Domain(website) != "" && h == hashes[0] {
				kind = "domain"
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO suppression (hash, kind, reason) VALUES ($1,$2,$3) ON CONFLICT (hash) DO NOTHING`, h, kind, reason); err != nil {
				return err
			}
		}
		r, err := tx.ExecContext(ctx, `DELETE FROM prospects WHERE (domain_norm IS NOT NULL AND domain_norm=NULLIF($1,'')) OR (name_norm=$2 AND city_norm=$3)`,
			qc.Domain(website), qc.NormName(name), qc.NormCity(city))
		if err != nil {
			return err
		}
		n, _ := r.RowsAffected()
		removed = int(n)
		return nil
	})
	return removed, err
}

type querier interface {
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
}

func stringsQuery(ctx context.Context, db querier, q string, args ...any) ([]string, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
