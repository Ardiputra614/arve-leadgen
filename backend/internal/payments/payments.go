// Package payments memutuskan status order dari callback, rekonsiliasi, atau kembalinya klien.
// Isi callback tidak dipercaya: hanya reference dan trx_id yang dipakai, status ditanyakan ke API iPaymu.
package payments

import (
	"context"
	"strings"

	"github.com/Ardiputra614/arve-leadgen/backend/internal/ipaymu"
)

// Prefix reference milik ARVE Leadgen. Akun iPaymu dipakai bersama proyek lain (ARVEPoS memakai UUID dan DEP-).
const Prefix = "LG-"

type Outcome string

const (
	Foreign   Outcome = "foreign" // bukan milik Leadgen: balas 200, tidak ada perubahan
	Paid      Outcome = "paid"    // order lunas (baru atau sudah sebelumnya)
	Pending   Outcome = "pending"
	Expired   Outcome = "expired"
	Failed    Outcome = "failed"
	Review    Outcome = "review"  // tidak cocok: order tidak berubah, pemilik diberi tahu
	Ignored   Outcome = "ignored" // transaksi lain yang tidak lunas, tidak relevan
	ErrRemote Outcome = "error"   // iPaymu tidak bisa dihubungi: balas 502 agar dikirim ulang
)

type Order struct {
	ID, Reference, Status string
	Price                 int64
}

type Repo interface {
	OrderByReference(ctx context.Context, ref string) (*Order, error)
	LogEvent(ctx context.Context, ref, trx, source, outcome, payload string)
	// MarkPaid melunasi order (dalam satu transaksi DB, termasuk membuat campaign dan job).
	// applied=false bila order sudah tidak bisa dilunasi (mis. sudah paid oleh proses lain).
	MarkPaid(ctx context.Context, orderID, trxID string) (applied bool, err error)
	MarkReview(ctx context.Context, orderID, trxID, note string) error
	MarkPaymentState(ctx context.Context, orderID, trxID, state string) error
}

type Checker interface {
	CheckTransaction(ctx context.Context, trxID string) (ipaymu.Status, error)
}

type Service struct {
	Repo     Repo
	Checker  Checker
	OnPaid   func(orderID string)
	OnReview func(ref, note string)
}

// Settle memproses satu sinyal pembayaran. source: callback | reconcile | return.
func (s *Service) Settle(ctx context.Context, ref, trx, source, payload string) (Outcome, error) {
	ref, trx = strings.TrimSpace(ref), strings.TrimSpace(trx)
	if !strings.HasPrefix(ref, Prefix) {
		s.Repo.LogEvent(ctx, ref, trx, source, string(Foreign), payload)
		return Foreign, nil
	}
	o, err := s.Repo.OrderByReference(ctx, ref)
	if err != nil {
		return ErrRemote, err
	}
	if o == nil {
		s.Repo.LogEvent(ctx, ref, trx, source, string(Foreign), payload)
		return Foreign, nil
	}
	if o.Status == "paid" {
		s.Repo.LogEvent(ctx, ref, trx, source, "duplicate", payload)
		return Paid, nil
	}
	st, err := s.Checker.CheckTransaction(ctx, trx)
	if err != nil {
		s.Repo.LogEvent(ctx, ref, trx, source, string(ErrRemote), payload)
		return ErrRemote, err
	}
	review := func(note string) (Outcome, error) {
		if err := s.Repo.MarkReview(ctx, o.ID, trx, note); err != nil {
			return ErrRemote, err
		}
		s.Repo.LogEvent(ctx, ref, trx, source, string(Review)+": "+note, payload)
		if s.OnReview != nil {
			s.OnReview(ref, note)
		}
		return Review, nil
	}
	if st.ReferenceID != ref {
		if st.State == "PAID" {
			if st.ReferenceID == "" {
				return review("transaksi lunas tanpa ReferenceId")
			}
			return review("ReferenceId transaksi milik " + st.ReferenceID)
		}
		s.Repo.LogEvent(ctx, ref, trx, source, string(Ignored), payload)
		return Ignored, nil
	}
	switch st.State {
	case "PAID":
		if st.Amount == nil || *st.Amount < float64(o.Price) {
			return review("nominal kurang dari harga order")
		}
		if o.Status == "cancelled" || o.Status == "refunded" {
			return review("pembayaran masuk untuk order berstatus " + o.Status)
		}
		applied, err := s.Repo.MarkPaid(ctx, o.ID, trx)
		if err != nil {
			return ErrRemote, err
		}
		s.Repo.LogEvent(ctx, ref, trx, source, string(Paid), payload)
		if applied && s.OnPaid != nil {
			s.OnPaid(o.ID)
		}
		return Paid, nil
	case "EXPIRED", "FAILED":
		if err := s.Repo.MarkPaymentState(ctx, o.ID, trx, strings.ToLower(st.State)); err != nil {
			return ErrRemote, err
		}
		s.Repo.LogEvent(ctx, ref, trx, source, strings.ToLower(st.State), payload)
		if st.State == "EXPIRED" {
			return Expired, nil
		}
		return Failed, nil
	default:
		if err := s.Repo.MarkPaymentState(ctx, o.ID, trx, "pending"); err != nil {
			return ErrRemote, err
		}
		s.Repo.LogEvent(ctx, ref, trx, source, string(Pending), payload)
		return Pending, nil
	}
}
