package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/Ardiputra614/arve-leadgen/backend/internal/payments"
	"github.com/Ardiputra614/arve-leadgen/backend/internal/qc"
)

const OrderPayWindow = 24 * time.Hour

type Package struct {
	ID     string `json:"id"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	Price  int64  `json:"price"`
	Quota  int    `json:"quota"`
	Days   int    `json:"days"`
	Active bool   `json:"active"`
}

func (s *Store) Packages(ctx context.Context, activeOnly bool) ([]Package, error) {
	q := `SELECT id, code, name, price, quota, days, active FROM packages`
	if activeOnly {
		q += ` WHERE active`
	}
	rows, err := s.DB.QueryContext(ctx, q+` ORDER BY sort, price`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Package
	for rows.Next() {
		var p Package
		if err := rows.Scan(&p.ID, &p.Code, &p.Name, &p.Price, &p.Quota, &p.Days, &p.Active); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) UpdatePackage(ctx context.Context, p Package) error {
	if p.Price < 10000 || p.Quota < 1 || p.Quota > 2000 || p.Days < 1 || strings.TrimSpace(p.Name) == "" {
		return UserError("Harga minimal Rp10.000, kuota 1–2000, masa layanan minimal 1 hari.")
	}
	r, err := s.DB.ExecContext(ctx, `UPDATE packages SET name=$2, price=$3, quota=$4, days=$5, active=$6, updated_at=now() WHERE id=$1`,
		p.ID, strings.TrimSpace(p.Name), p.Price, p.Quota, p.Days, p.Active)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

type NewOrder struct {
	PackageCode string        `json:"package_code"`
	Company     string        `json:"company"`
	ContactName string        `json:"contact_name"`
	Email       string        `json:"email"`
	Phone       string        `json:"phone"`
	Website     string        `json:"website"`
	Brief       qc.OrderBrief `json:"brief"`
	AcceptTerms bool          `json:"accept_terms"`
}

type CreatedOrder struct {
	ID, Reference, Token, Status string
	Price                        int64
	PackageName                  string
	Flags                        []string
}

// newReference: LG- + 10 karakter acak huruf besar/angka (tanpa huruf yang mirip).
func newReference() string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return payments.Prefix + string(b)
}

// CreateOrder membuat klien + order. Brief yang ditandai berstatus needs_review dan belum bisa dibayar.
func (s *Store) CreateOrder(ctx context.Context, in NewOrder) (*CreatedOrder, error) {
	in.Company, in.ContactName = strings.TrimSpace(in.Company), strings.TrimSpace(in.ContactName)
	in.Email, in.Phone, in.Website = strings.ToLower(strings.TrimSpace(in.Email)), strings.TrimSpace(in.Phone), strings.TrimSpace(in.Website)
	switch {
	case !in.AcceptTerms:
		return nil, UserError("Setujui syarat layanan terlebih dahulu.")
	case len(in.Company) < 2 || len(in.Company) > 120:
		return nil, UserError("Nama perusahaan 2–120 karakter.")
	case len(in.ContactName) < 2 || len(in.ContactName) > 80:
		return nil, UserError("Nama kontak 2–80 karakter.")
	case !strings.Contains(in.Email, "@") || len(in.Email) > 120:
		return nil, UserError("Email tidak valid.")
	case len(in.Phone) > 30 || len(in.Website) > 200:
		return nil, UserError("Telepon atau website terlalu panjang.")
	}
	brief, msg, flags := qc.CheckBrief(in.Brief)
	if msg != "" {
		return nil, UserError(msg)
	}
	var p Package
	err := s.DB.QueryRowContext(ctx, `SELECT id, code, name, price, quota, days FROM packages WHERE code=$1 AND active`, in.PackageCode).
		Scan(&p.ID, &p.Code, &p.Name, &p.Price, &p.Quota, &p.Days)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, UserError("Paket tidak tersedia.")
	}
	if err != nil {
		return nil, err
	}
	status := "awaiting_payment"
	if len(flags) > 0 {
		status = "needs_review"
	}
	if flags == nil {
		flags = []string{}
	}
	token, th := RandomToken()
	out := &CreatedOrder{Reference: newReference(), Token: token, Status: status, Price: p.Price, PackageName: p.Name, Flags: flags}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		var clientID string
		if err := tx.QueryRowContext(ctx, `INSERT INTO clients (company, contact_name, email, phone, website) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			in.Company, in.ContactName, in.Email, in.Phone, in.Website).Scan(&clientID); err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, `INSERT INTO orders (reference, access_token_hash, client_id, package_id, package_name, price, quota, days, status, brief, brief_flags, expires_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id`,
			out.Reference, th, clientID, p.ID, p.Name, p.Price, p.Quota, p.Days, status, jsonText(brief), jsonText(flags), s.Now().Add(OrderPayWindow)).Scan(&out.ID)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

type PortalOrder struct {
	ID          string        `json:"-"`
	Reference   string        `json:"reference"`
	Status      string        `json:"status"`
	PackageName string        `json:"package_name"`
	Price       int64         `json:"price"`
	Quota       int           `json:"quota"`
	Company     string        `json:"company"`
	ContactName string        `json:"contact_name"`
	Email       string        `json:"email"`
	Brief       qc.OrderBrief `json:"brief"`
	ExpiresAt   time.Time     `json:"expires_at"`
	PaidAt      *time.Time    `json:"paid_at"`
	CheckoutURL string        `json:"checkout_url,omitempty"`
	TrxID       string        `json:"-"`
	Campaign    *PortalCamp   `json:"campaign,omitempty"`
}

type PortalCamp struct {
	ID          string     `json:"-"`
	Status      string     `json:"status"`
	Approved    int        `json:"approved"`
	Delivered   int        `json:"delivered"`
	Deadline    time.Time  `json:"deadline"`
	DeliveredAt *time.Time `json:"delivered_at"`
}

// PortalOrder mengambil order milik pemegang token. Token salah = tidak ditemukan (tanpa membedakan).
func (s *Store) PortalOrder(ctx context.Context, ref, token string) (*PortalOrder, error) {
	var o PortalOrder
	var brief string
	var checkout, trx sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT o.id, o.reference, o.status, o.package_name, o.price, o.quota, c.company, c.contact_name, c.email,
			o.brief::text, o.expires_at, o.paid_at, p.checkout_url, p.provider_trx_id
		FROM orders o JOIN clients c ON c.id=o.client_id LEFT JOIN payments p ON p.order_id=o.id
		WHERE o.reference=$1 AND o.access_token_hash=$2`, ref, HashToken(token)).
		Scan(&o.ID, &o.Reference, &o.Status, &o.PackageName, &o.Price, &o.Quota, &o.Company, &o.ContactName, &o.Email,
			&brief, &o.ExpiresAt, &o.PaidAt, &checkout, &trx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(brief), &o.Brief)
	o.CheckoutURL, o.TrxID = checkout.String, trx.String
	if o.Status == "awaiting_payment" && !s.Now().Before(o.ExpiresAt) {
		o.Status = "expired"
	}
	var c PortalCamp
	err = s.DB.QueryRowContext(ctx, `SELECT id, status, deadline, delivered_at,
			(SELECT count(*) FROM campaign_prospects WHERE campaign_id=campaigns.id AND status='approved'),
			(SELECT count(*) FROM campaign_prospects WHERE campaign_id=campaigns.id AND status='delivered')
		FROM campaigns WHERE order_id=$1`, o.ID).Scan(&c.ID, &c.Status, &c.Deadline, &c.DeliveredAt, &c.Approved, &c.Delivered)
	if err == nil {
		o.Campaign = &c
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	return &o, nil
}

// SavePayment menyimpan transaksi iPaymu yang baru dibuat untuk order.
func (s *Store) SavePayment(ctx context.Context, orderID string, amount int64, mode, checkoutURL, sessionID string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO payments (order_id, amount, mode, checkout_url, session_id) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (order_id) DO UPDATE SET checkout_url=EXCLUDED.checkout_url, session_id=EXCLUDED.session_id, updated_at=now()`,
		orderID, amount, mode, checkoutURL, sessionID)
	return err
}

// ApproveHeldOrder: pemilik meloloskan order yang briefnya ditahan, sehingga klien bisa membayar.
func (s *Store) ApproveHeldOrder(ctx context.Context, ref string) error {
	r, err := s.DB.ExecContext(ctx, `UPDATE orders SET status='awaiting_payment', expires_at=$2 WHERE reference=$1 AND status='needs_review'`, ref, s.Now().Add(OrderPayWindow))
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return UserError("Order tidak dalam status ditahan.")
	}
	return nil
}

func (s *Store) CancelOrder(ctx context.Context, ref string) error {
	r, err := s.DB.ExecContext(ctx, `UPDATE orders SET status='cancelled' WHERE reference=$1 AND status IN ('needs_review','awaiting_payment','expired','review_required')`, ref)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return UserError("Order ini tidak bisa dibatalkan.")
	}
	return nil
}

// MarkRefunded dicatat pemilik setelah refund diproses di dashboard iPaymu.
func (s *Store) MarkRefunded(ctx context.Context, ref, note string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var id string
		if err := tx.QueryRowContext(ctx, `UPDATE orders SET status='refunded' WHERE reference=$1 AND status IN ('paid','review_required') RETURNING id`, ref).Scan(&id); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return UserError("Hanya order lunas atau review yang bisa ditandai refund.")
			}
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE payments SET status='refunded', note=$2, updated_at=now() WHERE order_id=$1`, id, note); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE campaigns SET status='paused', pause_reason='refund' WHERE order_id=$1 AND status <> 'delivered'`, id)
		return err
	})
}

// ---------- payments.Repo ----------

func (s *Store) OrderByReference(ctx context.Context, ref string) (*payments.Order, error) {
	var o payments.Order
	err := s.DB.QueryRowContext(ctx, `SELECT id, reference, status, price FROM orders WHERE reference=$1`, ref).Scan(&o.ID, &o.Reference, &o.Status, &o.Price)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &o, err
}

func (s *Store) LogEvent(ctx context.Context, ref, trx, source, outcome, payload string) {
	if len(payload) > 8000 {
		payload = payload[:8000]
	}
	_, _ = s.DB.ExecContext(ctx, `INSERT INTO payment_events (reference, trx_id, source, outcome, payload) VALUES ($1,$2,$3,$4,$5)`, ref, trx, source, outcome, payload)
}

// MarkPaid melunasi order dan langsung membuat campaign + job riset pertama, dalam satu transaksi.
func (s *Store) MarkPaid(ctx context.Context, orderID, trxID string) (bool, error) {
	applied := false
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var clientID, brief string
		var quota, days int
		err := tx.QueryRowContext(ctx, `UPDATE orders SET status='paid', paid_at=now()
			WHERE id=$1 AND status IN ('awaiting_payment','expired','review_required')
			RETURNING client_id, brief::text, quota, days`, orderID).Scan(&clientID, &brief, &quota, &days)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		applied = true
		if _, err := tx.ExecContext(ctx, `UPDATE payments SET status='paid', provider_trx_id=$2, updated_at=now() WHERE order_id=$1`, orderID, trxID); err != nil {
			return err
		}
		var b qc.OrderBrief
		_ = json.Unmarshal([]byte(brief), &b)
		niche := s.SettingString(ctx, "niche", "umum")
		var campID string
		if err := tx.QueryRowContext(ctx, `INSERT INTO campaigns (order_id, client_id, niche, cities, business_types, quota, deadline)
			VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, orderID, clientID, niche, jsonText(b.Cities), jsonText(b.BusinessTypes),
			quota, s.Now().Add(time.Duration(min(days, 14))*24*time.Hour)).Scan(&campID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO jobs (campaign_id, target) VALUES ($1,$2)`, campID, overfetch(quota))
		return err
	})
	return applied, err
}

// overfetch: QC membuang sebagian prospek, jadi agent diminta mencari lebih banyak dari kuota.
func overfetch(n int) int { return n + n*6/10 }

func (s *Store) MarkReview(ctx context.Context, orderID, trxID, note string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE orders SET status='review_required' WHERE id=$1 AND status <> 'paid'`, orderID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE payments SET status='review_required', provider_trx_id=COALESCE(provider_trx_id, NULLIF($2,'')), note=$3, updated_at=now()
			WHERE order_id=$1 AND status <> 'paid'`, orderID, trxID, note)
		return err
	})
}

func (s *Store) MarkPaymentState(ctx context.Context, orderID, trxID, state string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE payments SET provider_trx_id=COALESCE(provider_trx_id, NULLIF($2,'')), updated_at=now(),
			status=CASE WHEN $3='pending' THEN status ELSE $3 END WHERE order_id=$1 AND status='pending'`, orderID, trxID, state); err != nil {
			return err
		}
		if state == "expired" || state == "failed" {
			_, err := tx.ExecContext(ctx, `UPDATE orders SET status='expired' WHERE id=$1 AND status='awaiting_payment'`, orderID)
			return err
		}
		return nil
	})
}

type PendingPayment struct{ Reference, TrxID string }

// PendingForReconcile: order belum lunas yang dibuat dalam jendela rekonsiliasi.
func (s *Store) PendingForReconcile(ctx context.Context, since time.Time) ([]PendingPayment, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT o.reference, COALESCE(p.provider_trx_id,'') FROM orders o JOIN payments p ON p.order_id=o.id
		WHERE o.status IN ('awaiting_payment','expired') AND o.created_at >= $1`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PendingPayment
	for rows.Next() {
		var p PendingPayment
		if err := rows.Scan(&p.Reference, &p.TrxID); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) ExpireOrders(ctx context.Context) {
	_, _ = s.DB.ExecContext(ctx, `UPDATE orders SET status='expired' WHERE status='awaiting_payment' AND expires_at <= now()`)
}
