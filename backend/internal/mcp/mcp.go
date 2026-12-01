// Package mcp menyediakan server MCP "Streamable HTTP" minimal untuk ARVE AGENT.
// Hasil audit arve-agent: agent tidak punya tool POST HTTP biasa, tetapi bisa memakai server MCP
// lewat ~/.arve/mcp.json. Server ini stateless: setiap request membawa token Bearer.
package mcp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/Ardiputra614/arve-leadgen/backend/internal/qc"
)

const ProtocolVersion = "2025-06-18"

type Backend interface {
	Authenticate(ctx context.Context, token string) (agentName string, ok bool)
	ClaimJob(ctx context.Context, agent string) (map[string]any, error)
	Heartbeat(ctx context.Context, agent, jobID, note string) error
	SubmitProspects(ctx context.Context, agent, jobID string, items []qc.Input) (map[string]any, error)
	CompleteJob(ctx context.Context, agent, jobID, summary string) (map[string]any, error)
	FailJob(ctx context.Context, agent, jobID, reason string) error
}

type Server struct{ B Backend }

const instructions = `Server ARVE Leadgen. Alur: leadgen_claim_job -> riset (skill leadgen-worker) -> leadgen_submit_prospects (maks 25 per panggilan) -> leadgen_heartbeat tiap ~10 menit -> leadgen_complete_job. Bila tidak bisa lanjut: leadgen_fail_job. Jangan pernah menghubungi prospek. Hanya data perusahaan dari sumber publik.`

type tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func obj(props map[string]any, req ...string) map[string]any {
	return map[string]any{"type": "object", "properties": props, "required": req}
}

var str = map[string]any{"type": "string"}

var tools = []tool{
	{"leadgen_claim_job", "Ambil satu job riset yang menunggu. Mengembalikan brief, target jumlah, kota, daftar domain yang sudah ada (jangan dikirim ulang), dan deadline. Bila kosong, tidak ada pekerjaan.", obj(map[string]any{})},
	{"leadgen_heartbeat", "Laporkan job masih dikerjakan. Panggil kira-kira tiap 10 menit.", obj(map[string]any{"job_id": str, "note": str}, "job_id")},
	{"leadgen_submit_prospects", "Kirim prospek hasil riset (maks 25 per panggilan). Setiap prospek: name, category, city, province, website, company_email (email umum perusahaan saja), company_phone (telepon kantor yang dipajang usaha), sources [{url, evidence, verified_at RFC3339}], criteria {business_type, product_need, location, data_validity, activity: {score, evidence}}, flags (large_company/public_institution/public_figure bila relevan). Server menjalankan QC dan mengembalikan hasil per prospek.",
		obj(map[string]any{"job_id": str, "prospects": map[string]any{"type": "array", "items": map[string]any{"type": "object"}}}, "job_id", "prospects")},
	{"leadgen_complete_job", "Tandai job selesai. summary = ringkasan singkat apa yang dikerjakan dan kendala.", obj(map[string]any{"job_id": str, "summary": str}, "job_id")},
	{"leadgen_fail_job", "Tandai job gagal dengan alasan. Job dicoba ulang otomatis bila batas belum habis.", obj(map[string]any{"job_id": str, "reason": str}, "job_id", "reason")},
}

type rpcReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	token := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	agent, ok := s.B.Authenticate(r.Context(), token)
	if token == "" || !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var req rpcReq
	if json.Unmarshal(body, &req) != nil || req.Method == "" {
		writeJSON(w, map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32700, "message": "parse error"}})
		return
	}
	if len(req.ID) == 0 { // notifikasi: tidak perlu jawaban
		w.WriteHeader(http.StatusAccepted)
		return
	}
	result, rpcErr := s.dispatch(r.Context(), agent, req)
	resp := map[string]any{"jsonrpc": "2.0", "id": req.ID}
	if rpcErr != nil {
		resp["error"] = rpcErr
	} else {
		resp["result"] = result
	}
	writeJSON(w, resp)
}

func (s *Server) dispatch(ctx context.Context, agent string, req rpcReq) (any, map[string]any) {
	switch req.Method {
	case "initialize":
		return map[string]any{"protocolVersion": ProtocolVersion, "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]any{"name": "arve-leadgen", "version": "1.2.0"}, "instructions": instructions}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": tools}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(req.Params, &p) != nil {
			return nil, map[string]any{"code": -32602, "message": "invalid params"}
		}
		out, err := s.call(ctx, agent, p.Name, p.Arguments)
		if err != nil {
			return toolResult(map[string]any{"error": err.Error()}, true), nil
		}
		return toolResult(out, false), nil
	}
	return nil, map[string]any{"code": -32601, "message": "method not found"}
}

func (s *Server) call(ctx context.Context, agent, name string, raw json.RawMessage) (any, error) {
	var a struct {
		JobID     string     `json:"job_id"`
		Note      string     `json:"note"`
		Summary   string     `json:"summary"`
		Reason    string     `json:"reason"`
		Prospects []qc.Input `json:"prospects"`
	}
	if len(raw) > 0 && json.Unmarshal(raw, &a) != nil {
		return nil, errf("argumen tidak valid: periksa format JSON (verified_at harus RFC3339)")
	}
	switch name {
	case "leadgen_claim_job":
		job, err := s.B.ClaimJob(ctx, agent)
		if err != nil {
			return nil, err
		}
		if job == nil {
			return map[string]any{"job": nil, "message": "Tidak ada job. Selesai untuk siklus ini."}, nil
		}
		return job, nil
	case "leadgen_heartbeat":
		return map[string]any{"ok": true}, s.B.Heartbeat(ctx, agent, a.JobID, a.Note)
	case "leadgen_submit_prospects":
		if len(a.Prospects) == 0 || len(a.Prospects) > 25 {
			return nil, errf("kirim 1 sampai 25 prospek per panggilan")
		}
		return s.B.SubmitProspects(ctx, agent, a.JobID, a.Prospects)
	case "leadgen_complete_job":
		return s.B.CompleteJob(ctx, agent, a.JobID, a.Summary)
	case "leadgen_fail_job":
		return map[string]any{"ok": true}, s.B.FailJob(ctx, agent, a.JobID, a.Reason)
	}
	return nil, errf("tool tidak dikenal: " + name)
}

type msgErr string

func (e msgErr) Error() string { return string(e) }
func errf(s string) error      { return msgErr(s) }

func toolResult(v any, isErr bool) map[string]any {
	b, _ := json.Marshal(v)
	return map[string]any{"content": []map[string]any{{"type": "text", "text": string(b)}}, "isError": isErr}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
