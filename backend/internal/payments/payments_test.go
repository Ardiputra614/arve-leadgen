package payments

import (
	"context"
	"errors"
	"testing"

	"github.com/Ardiputra614/arve-leadgen/backend/internal/ipaymu"
)

type fakeRepo struct {
	orders  map[string]*Order
	events  []string
	paid    []string
	reviews []string
}

func (f *fakeRepo) OrderByReference(_ context.Context, ref string) (*Order, error) {
	return f.orders[ref], nil
}
func (f *fakeRepo) LogEvent(_ context.Context, ref, trx, source, outcome, _ string) {
	f.events = append(f.events, outcome)
}
func (f *fakeRepo) MarkPaid(_ context.Context, id, trx string) (bool, error) {
	for _, o := range f.orders {
		if o.ID == id {
			if o.Status == "paid" {
				return false, nil
			}
			o.Status = "paid"
		}
	}
	f.paid = append(f.paid, id)
	return true, nil
}
func (f *fakeRepo) MarkReview(_ context.Context, id, trx, note string) error {
	f.reviews = append(f.reviews, note)
	return nil
}
func (f *fakeRepo) MarkPaymentState(context.Context, string, string, string) error { return nil }

type fakeChecker struct {
	st    ipaymu.Status
	err   error
	calls int
}

func (f *fakeChecker) CheckTransaction(context.Context, string) (ipaymu.Status, error) {
	f.calls++
	return f.st, f.err
}

func amt(v float64) *float64 { return &v }

func setup(st ipaymu.Status, err error) (*Service, *fakeRepo, *fakeChecker) {
	r := &fakeRepo{orders: map[string]*Order{"LG-1": {ID: "o1", Reference: "LG-1", Status: "awaiting_payment", Price: 750000}}}
	c := &fakeChecker{st: st, err: err}
	return &Service{Repo: r, Checker: c}, r, c
}

func TestPaidWhenAllMatches(t *testing.T) {
	s, r, _ := setup(ipaymu.Status{State: "PAID", ReferenceID: "LG-1", Amount: amt(750000)}, nil)
	paidCalls := 0
	s.OnPaid = func(string) { paidCalls++ }
	out, err := s.Settle(context.Background(), "LG-1", "T1", "callback", "{}")
	if err != nil || out != Paid || len(r.paid) != 1 || paidCalls != 1 {
		t.Fatalf("harus lunas: %v %v %v", out, err, r.paid)
	}
}

func TestForeignReferenceNeverQueriesIpaymu(t *testing.T) {
	for _, ref := range []string{"6f1c-uuid-arvepos", "DEP-123", "LG-tidak-ada"} {
		s, r, c := setup(ipaymu.Status{}, nil)
		out, _ := s.Settle(context.Background(), ref, "T1", "callback", "")
		if out != Foreign || c.calls != 0 || len(r.paid) != 0 {
			t.Fatalf("%s: harus foreign tanpa cek iPaymu, dapat %v (calls %d)", ref, out, c.calls)
		}
	}
}

func TestDuplicateCallbackNoChange(t *testing.T) {
	s, r, c := setup(ipaymu.Status{}, nil)
	r.orders["LG-1"].Status = "paid"
	out, _ := s.Settle(context.Background(), "LG-1", "T1", "callback", "")
	if out != Paid || c.calls != 0 || len(r.paid) != 0 {
		t.Fatalf("duplikat tidak boleh memproses ulang: %v", out)
	}
}

func TestUnderpaidGoesToReview(t *testing.T) {
	s, r, _ := setup(ipaymu.Status{State: "PAID", ReferenceID: "LG-1", Amount: amt(500000)}, nil)
	out, _ := s.Settle(context.Background(), "LG-1", "T1", "callback", "")
	if out != Review || len(r.paid) != 0 || len(r.reviews) != 1 {
		t.Fatalf("nominal kurang harus review: %v", out)
	}
}

func TestMismatchedOrMissingReferenceGoesToReview(t *testing.T) {
	for _, ref := range []string{"LG-2", ""} {
		s, r, _ := setup(ipaymu.Status{State: "PAID", ReferenceID: ref, Amount: amt(750000)}, nil)
		out, _ := s.Settle(context.Background(), "LG-1", "T1", "callback", "")
		if out != Review || len(r.paid) != 0 {
			t.Fatalf("ReferenceId %q harus review, dapat %v", ref, out)
		}
	}
}

func TestRemoteErrorAsksForRetry(t *testing.T) {
	s, r, _ := setup(ipaymu.Status{}, errors.New("timeout"))
	out, err := s.Settle(context.Background(), "LG-1", "T1", "callback", "")
	if out != ErrRemote || err == nil || len(r.paid) != 0 {
		t.Fatalf("error iPaymu harus ErrRemote: %v", out)
	}
}

func TestLatePaymentOnExpiredOrderStillPaid(t *testing.T) {
	s, r, _ := setup(ipaymu.Status{State: "PAID", ReferenceID: "LG-1", Amount: amt(750000)}, nil)
	r.orders["LG-1"].Status = "expired"
	if out, _ := s.Settle(context.Background(), "LG-1", "T1", "reconcile", ""); out != Paid {
		t.Fatalf("bayar terlambat harus tetap dilunasi: %v", out)
	}
}

func TestPaymentOnCancelledOrderGoesToReview(t *testing.T) {
	s, r, _ := setup(ipaymu.Status{State: "PAID", ReferenceID: "LG-1", Amount: amt(750000)}, nil)
	r.orders["LG-1"].Status = "cancelled"
	if out, _ := s.Settle(context.Background(), "LG-1", "T1", "callback", ""); out != Review {
		t.Fatalf("order batal yang dibayar harus review: %v", out)
	}
}

func TestPendingAndExpired(t *testing.T) {
	s, _, _ := setup(ipaymu.Status{State: "PENDING", ReferenceID: "LG-1"}, nil)
	if out, _ := s.Settle(context.Background(), "LG-1", "T1", "return", ""); out != Pending {
		t.Fatalf("pending: %v", out)
	}
	s, _, _ = setup(ipaymu.Status{State: "EXPIRED", ReferenceID: "LG-1"}, nil)
	if out, _ := s.Settle(context.Background(), "LG-1", "T1", "reconcile", ""); out != Expired {
		t.Fatalf("expired: %v", out)
	}
}
