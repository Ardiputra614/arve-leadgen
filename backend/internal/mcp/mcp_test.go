package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Ardiputra614/arve-leadgen/backend/internal/qc"
)

type fakeBackend struct{ submitted int }

func (f *fakeBackend) Authenticate(_ context.Context, t string) (string, bool) {
	return "agent-1", t == "good"
}
func (f *fakeBackend) ClaimJob(context.Context, string) (map[string]any, error) {
	return map[string]any{"job_id": "J1"}, nil
}
func (f *fakeBackend) Heartbeat(context.Context, string, string, string) error { return nil }
func (f *fakeBackend) SubmitProspects(_ context.Context, _, _ string, items []qc.Input) (map[string]any, error) {
	f.submitted += len(items)
	return map[string]any{"accepted": len(items)}, nil
}
func (f *fakeBackend) CompleteJob(context.Context, string, string, string) (map[string]any, error) {
	return map[string]any{"ok": true}, nil
}
func (f *fakeBackend) FailJob(context.Context, string, string, string) error { return nil }

func post(t *testing.T, h http.Handler, token, body string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func TestRejectsBadToken(t *testing.T) {
	rec, _ := post(t, &Server{&fakeBackend{}}, "bad", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("harus 401, dapat %d", rec.Code)
	}
}

func TestInitializeAndListTools(t *testing.T) {
	s := &Server{&fakeBackend{}}
	_, out := post(t, s, "good", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	if out["result"].(map[string]any)["protocolVersion"] != ProtocolVersion {
		t.Fatalf("initialize salah: %v", out)
	}
	rec, _ := post(t, s, "good", `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("notifikasi harus 202, dapat %d", rec.Code)
	}
	_, out = post(t, s, "good", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	if n := len(out["result"].(map[string]any)["tools"].([]any)); n != 5 {
		t.Fatalf("harus 5 tool, dapat %d", n)
	}
}

func TestSubmitLimits(t *testing.T) {
	b := &fakeBackend{}
	s := &Server{b}
	_, out := post(t, s, "good", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"leadgen_submit_prospects","arguments":{"job_id":"J1","prospects":[]}}}`)
	if out["result"].(map[string]any)["isError"] != true {
		t.Fatal("daftar kosong harus error")
	}
	_, out = post(t, s, "good", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"leadgen_submit_prospects","arguments":{"job_id":"J1","prospects":[{"name":"A","sources":[{"url":"https://a.example","verified_at":"2026-12-01T10:00:00Z"}]}]}}}`)
	if out["result"].(map[string]any)["isError"] != false || b.submitted != 1 {
		t.Fatalf("submit harus diterima: %v", out)
	}
}
