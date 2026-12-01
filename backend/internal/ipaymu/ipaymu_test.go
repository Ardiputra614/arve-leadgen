package ipaymu

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSignMatchesFormula(t *testing.T) {
	body := `{"transactionId":"123"}`
	h := sha256.Sum256([]byte(body))
	m := hmac.New(sha256.New, []byte("KEY"))
	m.Write([]byte("POST:VA1:" + hex.EncodeToString(h[:]) + ":KEY"))
	want := hex.EncodeToString(m.Sum(nil))
	if got := Sign("post", "VA1", "KEY", body); got != want {
		t.Fatalf("signature salah: %s != %s", got, want)
	}
}

func TestParseStatus(t *testing.T) {
	cases := []struct {
		data map[string]any
		want string
	}{
		{map[string]any{"Status": 1.0, "ReferenceId": "LG-1", "Amount": 750000.0}, "PAID"},
		{map[string]any{"Status": "6"}, "PAID"},
		{map[string]any{"Status": 0.0, "TransactionStatusCode": 7.0}, "PAID"},
		{map[string]any{"Status": 0.0}, "PENDING"},
		{map[string]any{"Status": -2.0}, "EXPIRED"},
		{map[string]any{"StatusDesc": "Gagal"}, "FAILED"},
	}
	for _, c := range cases {
		if got := ParseStatus(c.data).State; got != c.want {
			t.Errorf("%v: dapat %s, harus %s", c.data, got, c.want)
		}
	}
	s := ParseStatus(map[string]any{"Status": 1.0, "ReferenceId": "LG-9", "Amount": "500000"})
	if s.ReferenceID != "LG-9" || s.Amount == nil || *s.Amount != 500000 {
		t.Fatalf("parse ref/amount salah: %+v", s)
	}
}

func TestCheckTransactionSendsSignedRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get("va") != "VA1" || r.Header.Get("signature") != Sign("POST", "VA1", "KEY", string(body)) {
			w.WriteHeader(401)
			return
		}
		if r.Header.Get("timestamp") != "20261201220000" {
			t.Errorf("timestamp WIB salah: %s", r.Header.Get("timestamp"))
		}
		json.NewEncoder(w).Encode(map[string]any{"Status": 200, "Success": true,
			"Data": map[string]any{"Status": 1, "ReferenceId": "LG-ABC", "Amount": 400000}})
	}))
	defer srv.Close()
	c := New("VA1", "KEY", srv.URL)
	c.Now = func() time.Time { return time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC) }
	st, err := c.CheckTransaction(context.Background(), "999")
	if err != nil {
		t.Fatal(err)
	}
	if st.State != "PAID" || st.ReferenceID != "LG-ABC" || *st.Amount != 400000 {
		t.Fatalf("status salah: %+v", st)
	}
}

func TestCallRejected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"Success": false, "Message": "unauthorized"})
	}))
	defer srv.Close()
	_, err := New("VA", "K", srv.URL).CheckTransaction(context.Background(), "1")
	if err == nil || err.Error() != "unauthorized" {
		t.Fatalf("harus error unauthorized, dapat %v", err)
	}
}
