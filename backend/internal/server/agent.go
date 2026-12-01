package server

import (
	"context"

	"github.com/Ardiputra614/arve-leadgen/backend/internal/qc"
)

// agentBackend menghubungkan server MCP ke store dan logika otonom.
type agentBackend struct{ s *Server }

func (a *agentBackend) Authenticate(ctx context.Context, token string) (string, bool) {
	if len(token) < 32 {
		return "", false
	}
	return a.s.st.AgentByToken(ctx, token)
}

func (a *agentBackend) ClaimJob(ctx context.Context, agent string) (map[string]any, error) {
	return a.s.st.ClaimJob(ctx, agent)
}

func (a *agentBackend) Heartbeat(ctx context.Context, agent, jobID, note string) error {
	return a.s.st.Heartbeat(ctx, agent, jobID, note)
}

func (a *agentBackend) SubmitProspects(ctx context.Context, agent, jobID string, items []qc.Input) (map[string]any, error) {
	return a.s.st.SubmitProspects(ctx, agent, jobID, items)
}

func (a *agentBackend) CompleteJob(ctx context.Context, agent, jobID, summary string) (map[string]any, error) {
	r, err := a.s.st.CompleteJob(ctx, agent, jobID, summary)
	if err != nil {
		return nil, err
	}
	if r.CampaignStatus == "awaiting_delivery" {
		a.s.autoDeliver(ctx, r.CampaignID)
	}
	return map[string]any{"ok": true, "campaign_status": r.CampaignStatus, "approved": r.Approved, "needed": r.Needed, "next_job_queued": r.NextJob}, nil
}

func (a *agentBackend) FailJob(ctx context.Context, agent, jobID, reason string) error {
	_, err := a.s.st.FailJob(ctx, agent, jobID, reason)
	return err
}
