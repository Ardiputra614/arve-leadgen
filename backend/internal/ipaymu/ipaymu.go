// Package ipaymu adalah klien iPaymu API v2 (Redirect Payment, cek transaksi, riwayat).
// Pola diambil dari ARVEPoS: isi callback tidak dipercaya, status selalu ditanyakan ke API.
package ipaymu

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	VA, APIKey, BaseURL string
	HTTP                *http.Client
	Now                 func() time.Time
}

func New(va, apiKey, baseURL string) *Client {
	return &Client{VA: va, APIKey: apiKey, BaseURL: strings.TrimRight(baseURL, "/"),
		HTTP: &http.Client{Timeout: 15 * time.Second}, Now: time.Now}
}

// Error adalah pesan yang aman ditampilkan; detail teknis ada di log pemanggil.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

var wib = time.FixedZone("WIB", 7*3600)

// Sign menghasilkan signature request iPaymu v2:
// HMAC-SHA256(apiKey, METHOD:VA:lower(hex(sha256(body))):apiKey).
func Sign(method, va, apiKey, body string) string {
	h := sha256.Sum256([]byte(body))
	m := hmac.New(sha256.New, []byte(apiKey))
	m.Write([]byte(strings.ToUpper(method) + ":" + va + ":" + hex.EncodeToString(h[:]) + ":" + apiKey))
	return hex.EncodeToString(m.Sum(nil))
}

func (c *Client) call(ctx context.Context, path string, body any) (map[string]any, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	payload := string(raw)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(raw))
	if err != nil {
		return nil, &Error{"Tidak dapat terhubung ke iPaymu."}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("va", c.VA)
	req.Header.Set("signature", Sign(http.MethodPost, c.VA, c.APIKey, payload))
	req.Header.Set("timestamp", c.Now().In(wib).Format("20060102150405"))
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, &Error{"Tidak dapat terhubung ke iPaymu."}
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	var out map[string]any
	if json.Unmarshal(data, &out) != nil {
		return nil, &Error{fmt.Sprintf("Balasan iPaymu tidak dikenali (HTTP %d).", res.StatusCode)}
	}
	if res.StatusCode >= 300 || out["Success"] == false {
		msg, _ := out["Message"].(string)
		if msg == "" {
			msg = "iPaymu menolak permintaan."
		}
		return nil, &Error{msg}
	}
	return out, nil
}

type PaymentRequest struct {
	Product     []string `json:"product"`
	Qty         []int    `json:"qty"`
	Price       []int64  `json:"price"`
	ReturnURL   string   `json:"returnUrl"`
	CancelURL   string   `json:"cancelUrl"`
	NotifyURL   string   `json:"notifyUrl"`
	ReferenceID string   `json:"referenceId"`
	BuyerName   string   `json:"buyerName"`
	BuyerEmail  string   `json:"buyerEmail"`
	BuyerPhone  string   `json:"buyerPhone,omitempty"`
	Expired     int      `json:"expired"`
	ExpiredType string   `json:"expiredType"`
}

type Checkout struct{ URL, SessionID string }

// CreatePayment membuat halaman bayar Redirect Payment.
func (c *Client) CreatePayment(ctx context.Context, p PaymentRequest) (Checkout, error) {
	out, err := c.call(ctx, "/api/v2/payment", p)
	if err != nil {
		return Checkout{}, err
	}
	d, _ := out["Data"].(map[string]any)
	u, _ := d["Url"].(string)
	if !strings.HasPrefix(u, "https://") {
		return Checkout{}, &Error{"iPaymu tidak mengembalikan alamat pembayaran."}
	}
	return Checkout{URL: u, SessionID: text(d["SessionID"])}, nil
}

// Status adalah status transaksi menurut API iPaymu (sumber kebenaran).
type Status struct {
	State       string // PAID, PENDING, EXPIRED, FAILED
	Amount      *float64
	ReferenceID string
}

func (c *Client) CheckTransaction(ctx context.Context, trxID string) (Status, error) {
	out, err := c.call(ctx, "/api/v2/transaction", map[string]any{"transactionId": trxID})
	if err != nil {
		return Status{}, err
	}
	d, _ := out["Data"].(map[string]any)
	return ParseStatus(d), nil
}

// ParseStatus menerjemahkan objek Data dari /api/v2/transaction.
func ParseStatus(d map[string]any) Status {
	code := num(d["Status"])
	desc := strings.ToLower(text(d["StatusDesc"]))
	txRaw := d["TransactionStatusCode"]
	if txRaw == nil {
		txRaw = d["transaction_status_code"]
	}
	txCode := num(txRaw)
	st := "PENDING"
	switch {
	case code == 1 || code == 6 || code == 7 || txCode == 7 || desc == "berhasil" || desc == "escrow":
		st = "PAID"
	case code == -2 || desc == "expired" || desc == "kadaluarsa":
		st = "EXPIRED"
	case code == -1 || code == 2 || code == 3 || code == 4 || code == 5 || desc == "gagal" || desc == "dibatalkan":
		st = "FAILED"
	}
	var amount *float64
	for _, k := range []string{"Amount", "SubTotal", "Total"} {
		if v, ok := d[k]; ok {
			if n := num(v); !math.IsNaN(n) && !math.IsInf(n, 0) {
				amount = &n
				break
			}
		}
	}
	ref := d["ReferenceId"]
	if ref == nil {
		ref = d["ReferenceID"]
	}
	return Status{State: st, Amount: amount, ReferenceID: text(ref)}
}

type HistoryItem struct{ TransactionID, ReferenceID string }

// History membaca satu halaman riwayat transaksi akun (semua proyek yang memakai akun ini).
func (c *Client) History(ctx context.Context, start, end time.Time, page int) ([]HistoryItem, int, error) {
	out, err := c.call(ctx, "/api/v2/history", map[string]any{"date": "created_at",
		"startdate": start.In(wib).Format("2006-01-02"), "enddate": end.In(wib).Format("2006-01-02"),
		"page": page, "limit": 20, "orderBy": "created_at", "order": "DESC"})
	if err != nil {
		return nil, 1, err
	}
	d, _ := out["Data"].(map[string]any)
	var list []any
	for _, k := range []string{"Transaction", "Transactions", "Data"} {
		if l, ok := d[k].([]any); ok {
			list = l
			break
		}
	}
	var items []HistoryItem
	for _, x := range list {
		t, _ := x.(map[string]any)
		id := t["TransactionId"]
		if id == nil {
			id = t["Id"]
		}
		if tid := text(id); tid != "" {
			items = append(items, HistoryItem{TransactionID: tid, ReferenceID: text(t["ReferenceId"])})
		}
	}
	total := 1
	if p, ok := d["Pagination"].(map[string]any); ok {
		if n := num(p["total_page"]); !math.IsNaN(n) && n > 0 {
			total = int(n)
		}
	}
	return items, total, nil
}

var ErrNotConfigured = errors.New("iPaymu belum dikonfigurasi")

func num(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil {
			return f
		}
	}
	return math.NaN()
}

func text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	b, _ := json.Marshal(v)
	return string(b)
}
