package orchestrator

import (
	"context"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
)

// Runner executes a case workflow. Temporal can implement this later;
// Phase 0 uses the in-process LocalRunner so verification stays simple.
type Runner interface {
	RunCase(ctx context.Context, req RunRequest) (RunResult, error)
}

// RunRequest starts one case (typically ap_extraction).
type RunRequest struct {
	CaseID   string
	ClientID string
	CaseType string
	ItemIDs  []string
}

// RunResult summarises workflow progress.
type RunResult struct {
	CaseID        string   `json:"case_id"`
	Status        string   `json:"status"`
	PendingReview []string `json:"pending_review"`
	Blocked       []string `json:"blocked"`
	Staged        []string `json:"staged"`
}

// LocalRunner is a no-Temporal placeholder that pipelines extract→checks→review.
type LocalRunner struct {
	Pipeline Pipeline
}

// Pipeline is the extract+checks+optional stage flow.
type Pipeline interface {
	ProcessItems(ctx context.Context, clientID string, itemIDs []string) (RunResult, error)
}

func (l LocalRunner) RunCase(ctx context.Context, req RunRequest) (RunResult, error) {
	if l.Pipeline == nil {
		return RunResult{CaseID: req.CaseID, Status: "noop"}, nil
	}
	res, err := l.Pipeline.ProcessItems(ctx, req.ClientID, req.ItemIDs)
	if err != nil {
		return res, err
	}
	res.CaseID = req.CaseID
	return res, nil
}

// Ensure LocalRunner satisfies Runner.
var _ Runner = LocalRunner{}

// ApprovalGate is the human batch-approval step before any ledger write.
type ApprovalGate interface {
	AwaitBatchApproval(ctx context.Context, clientID string, itemIDs []string) (domain.ApprovalRecord, error)
}
