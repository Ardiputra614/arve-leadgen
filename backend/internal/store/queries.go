package store

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// rows menjalankan query dan mengembalikan baris sebagai map. Kolom berakhiran _json di-parse sebagai JSON.
func (s *Store) rows(ctx context.Context, q string, args ...any) ([]map[string]any, error) {
	r, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	cols, _ := r.Columns()
	out := []map[string]any{}
	for r.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := r.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := map[string]any{}
		for i, c := range cols {
			v := vals[i]
			if b, ok := v.([]byte); ok {
				v = string(b)
			}
			if strings.HasSuffix(c, "_json") {
				if sv, ok := v.(string); ok {
					var j any
					if json.Unmarshal([]byte(sv), &j) == nil {
						v = j
					}
				}
				c = strings.TrimSuffix(c, "_json")
			}
			m[c] = v
		}
		out = append(out, m)
	}
	return out, r.Err()
}

func (s *Store) Overview(ctx context.Context) (map[string]any, error) {
	m := map[string]any{}
	var awaiting, review, paidMonth, campActive, campReady, needsReview, approvedMonth, failedJobs, alerts int
	var revenue int64
	err := s.DB.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM orders WHERE status='awaiting_payment' AND expires_at > now()),
		(SELECT count(*) FROM orders WHERE status IN ('review_required','needs_review')),
		(SELECT count(*) FROM orders WHERE status='paid' AND paid_at >= date_trunc('month', now())),
		(SELECT COALESCE(sum(price),0) FROM orders WHERE status='paid' AND paid_at >= date_trunc('month', now())),
		(SELECT count(*) FROM campaigns WHERE status='running'),
		(SELECT count(*) FROM campaigns WHERE status='awaiting_delivery'),
		(SELECT count(*) FROM campaign_prospects WHERE status='needs_review'),
		(SELECT count(*) FROM campaign_prospects WHERE status IN ('approved','delivered') AND created_at >= date_trunc('month', now())),
		(SELECT count(*) FROM jobs WHERE status IN ('failed','timed_out') AND created_at > now() - interval '7 days'),
		(SELECT count(*) FROM alerts WHERE resolved_at IS NULL)`).
		Scan(&awaiting, &review, &paidMonth, &revenue, &campActive, &campReady, &needsReview, &approvedMonth, &failedJobs, &alerts)
	if err != nil {
		return nil, err
	}
	m["orders_awaiting_payment"], m["orders_review"], m["orders_paid_month"], m["revenue_month"] = awaiting, review, paidMonth, revenue
	m["campaigns_running"], m["campaigns_awaiting_delivery"], m["prospects_needs_review"] = campActive, campReady, needsReview
	m["prospects_approved_month"], m["jobs_failed_7d"], m["alerts_open"] = approvedMonth, failedJobs, alerts
	m["autonomy_level"] = s.SettingString(ctx, "autonomy_level", "calibration")
	agent, err := s.rows(ctx, `SELECT id, status, heartbeat_at, claimed_at FROM jobs WHERE status='running' LIMIT 1`)
	if err != nil {
		return nil, err
	}
	if len(agent) > 0 {
		m["running_job"] = agent[0]
	}
	return m, nil
}

func (s *Store) ListOrders(ctx context.Context, status string) ([]map[string]any, error) {
	q := `SELECT o.reference, o.status, o.package_name, o.price, o.created_at, o.paid_at, o.expires_at, o.brief_flags::text AS flags_json,
		c.company, c.email, p.status AS payment_status, p.provider_trx_id, p.note AS payment_note, p.mode
		FROM orders o JOIN clients c ON c.id=o.client_id LEFT JOIN payments p ON p.order_id=o.id`
	var args []any
	if status != "" {
		q += ` WHERE o.status=$1`
		args = append(args, status)
	}
	return s.rows(ctx, q+` ORDER BY o.created_at DESC LIMIT 200`, args...)
}

func (s *Store) OrderDetail(ctx context.Context, ref string) (map[string]any, error) {
	rows, err := s.rows(ctx, `SELECT o.reference, o.status, o.package_name, o.price, o.quota, o.brief::text AS brief_json, o.brief_flags::text AS flags_json,
		o.created_at, o.paid_at, o.expires_at, c.company, c.contact_name, c.email, c.phone, c.website,
		p.status AS payment_status, p.provider_trx_id, p.checkout_url, p.note AS payment_note, p.mode,
		(SELECT id FROM campaigns WHERE order_id=o.id) AS campaign_id
		FROM orders o JOIN clients c ON c.id=o.client_id LEFT JOIN payments p ON p.order_id=o.id WHERE o.reference=$1`, ref)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	o := rows[0]
	o["events"], err = s.rows(ctx, `SELECT trx_id, source, outcome, received_at FROM payment_events WHERE reference=$1 ORDER BY id DESC LIMIT 50`, ref)
	return o, err
}

func (s *Store) ListCampaigns(ctx context.Context) ([]map[string]any, error) {
	return s.rows(ctx, `SELECT c.id, c.status, c.pause_reason, c.quota, c.deadline, c.created_at, c.delivered_at, c.cities::text AS cities_json,
		o.reference, cl.company,
		(SELECT count(*) FROM campaign_prospects WHERE campaign_id=c.id AND status='approved') AS approved,
		(SELECT count(*) FROM campaign_prospects WHERE campaign_id=c.id AND status='delivered') AS delivered,
		(SELECT count(*) FROM campaign_prospects WHERE campaign_id=c.id AND status='needs_review') AS needs_review
		FROM campaigns c JOIN orders o ON o.id=c.order_id JOIN clients cl ON cl.id=c.client_id ORDER BY c.created_at DESC LIMIT 200`)
}

func (s *Store) CampaignDetail(ctx context.Context, id string) (map[string]any, error) {
	rows, err := s.rows(ctx, `SELECT c.id, c.status, c.pause_reason, c.quota, c.deadline, c.created_at, c.delivered_at, c.niche,
		c.cities::text AS cities_json, c.business_types::text AS business_types_json, o.reference, o.brief::text AS brief_json, cl.company, cl.email
		FROM campaigns c JOIN orders o ON o.id=c.order_id JOIN clients cl ON cl.id=c.client_id WHERE c.id=$1`, id)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	c := rows[0]
	if c["jobs"], err = s.rows(ctx, `SELECT id, kind, status, target, attempts, claimed_at, heartbeat_at, finished_at, summary, error, created_at
		FROM jobs WHERE campaign_id=$1 ORDER BY created_at DESC`, id); err != nil {
		return nil, err
	}
	c["counts"], err = s.rows(ctx, `SELECT status, count(*) AS n FROM campaign_prospects WHERE campaign_id=$1 GROUP BY status`, id)
	return c, err
}

type ProspectFilter struct {
	CampaignID, Status, Search string
	Page                       int
}

func (s *Store) ListProspects(ctx context.Context, f ProspectFilter) (map[string]any, error) {
	where, args := []string{"true"}, []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(cond, "?", "$"+itoa(len(args))))
	}
	if f.CampaignID != "" {
		add("cp.campaign_id=?", f.CampaignID)
	}
	if f.Status != "" {
		add("cp.status=?", f.Status)
	}
	if q := strings.TrimSpace(f.Search); q != "" {
		add("(p.name ILIKE ? OR p.city ILIKE ? OR COALESCE(p.domain_norm,'') ILIKE ?)", "%"+q+"%")
	}
	if f.Page < 1 {
		f.Page = 1
	}
	const size = 25
	w := strings.Join(where, " AND ")
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM campaign_prospects cp JOIN prospects p ON p.id=cp.prospect_id WHERE `+w, args...).Scan(&total); err != nil {
		return nil, err
	}
	items, err := s.rows(ctx, `SELECT cp.id, cp.status, cp.score, cp.qc_reason, cp.criteria::text AS criteria_json, cp.created_at, cp.reported_at, cp.report_note,
		p.name, p.category, p.city, p.province, p.website, p.company_email, p.company_phone, o.reference, cl.company AS client,
		(SELECT json_agg(json_build_object('url', url, 'evidence', evidence, 'verified_at', verified_at) ORDER BY id)::text FROM prospect_sources WHERE prospect_id=p.id) AS sources_json
		FROM campaign_prospects cp JOIN prospects p ON p.id=cp.prospect_id JOIN campaigns c ON c.id=cp.campaign_id
		JOIN orders o ON o.id=c.order_id JOIN clients cl ON cl.id=c.client_id
		WHERE `+w+` ORDER BY cp.created_at DESC LIMIT `+itoa(size)+` OFFSET `+itoa((f.Page-1)*size), args...)
	if err != nil {
		return nil, err
	}
	return map[string]any{"items": items, "total": total, "page": f.Page, "page_size": size}, nil
}

// SetProspectStatus: keputusan manual pemilik/operator untuk prospek yang ditahan atau sampel QC.
func (s *Store) SetProspectStatus(ctx context.Context, id, status, reason string) (string, error) {
	if status != "approved" && status != "rejected" {
		return "", UserError("Status harus approved atau rejected.")
	}
	var campID string
	err := s.DB.QueryRowContext(ctx, `UPDATE campaign_prospects SET status=$2, qc_reason=$3 WHERE id=$1 AND status IN ('approved','needs_review','rejected') RETURNING campaign_id`,
		id, status, reason).Scan(&campID)
	if err != nil {
		return "", UserError("Prospek tidak bisa diubah (mungkin sudah terkirim).")
	}
	return campID, nil
}

func (s *Store) ListAlerts(ctx context.Context, open bool) ([]map[string]any, error) {
	q := `SELECT id, kind, message, ref, created_at, resolved_at FROM alerts`
	if open {
		q += ` WHERE resolved_at IS NULL`
	}
	return s.rows(ctx, q+` ORDER BY created_at DESC LIMIT 100`)
}

func (s *Store) ResolveAlert(ctx context.Context, id int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE alerts SET resolved_at=now() WHERE id=$1`, id)
	return err
}

func (s *Store) UnsentAlerts(ctx context.Context, since time.Time) ([]map[string]any, error) {
	return s.rows(ctx, `SELECT id, kind, message, ref FROM alerts WHERE resolved_at IS NULL AND created_at > $1 ORDER BY id`, since)
}

func (s *Store) ListAudit(ctx context.Context, limit int) ([]map[string]any, error) {
	return s.rows(ctx, `SELECT id, actor, action, object, detail::text AS detail_json, created_at FROM audit_logs ORDER BY id DESC LIMIT $1`, limit)
}

func (s *Store) SuppressionStats(ctx context.Context) ([]map[string]any, error) {
	return s.rows(ctx, `SELECT left(hash, 8) AS hash_prefix, kind, reason, created_at FROM suppression ORDER BY created_at DESC LIMIT 100`)
}

func (s *Store) SetCampaignPaused(ctx context.Context, id string, paused bool, reason string) error {
	from, to := "running", "paused"
	if !paused {
		from, to, reason = "paused", "running", ""
	}
	r, err := s.DB.ExecContext(ctx, `UPDATE campaigns SET status=$3, pause_reason=$4 WHERE id=$1 AND status=$2`, id, from, to, reason)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return UserError("Status campaign tidak sesuai.")
	}
	if !paused {
		_, err = s.advanceCampaign(ctx, id)
	}
	return err
}

// DailySummary untuk laporan Telegram harian.
func (s *Store) DailySummary(ctx context.Context) (map[string]any, error) {
	rows, err := s.rows(ctx, `SELECT
		(SELECT count(*) FROM orders WHERE created_at > now() - interval '1 day') AS orders_new,
		(SELECT count(*) FROM orders WHERE paid_at > now() - interval '1 day') AS orders_paid,
		(SELECT COALESCE(sum(price),0) FROM orders WHERE paid_at > now() - interval '1 day') AS revenue,
		(SELECT count(*) FROM campaign_prospects WHERE created_at > now() - interval '1 day' AND status IN ('approved','delivered')) AS approved,
		(SELECT COALESCE(sum(count),0) FROM deliveries WHERE sent_at > now() - interval '1 day') AS delivered,
		(SELECT count(*) FROM suppression WHERE created_at > now() - interval '1 day') AS optouts,
		(SELECT count(*) FROM alerts WHERE resolved_at IS NULL) AS alerts_open`)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

func itoa(n int) string { return strconv.Itoa(n) }
