package bas

import (
	"fmt"
	"strings"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/chris-pasquali/bookkeeping-factory/internal/tfn"
)

const (
	StateDraft           = "draft"
	StateAssembled       = "assembled"
	StateInReview        = "in_review"
	StateReadyForSignoff = "ready_for_signoff"
	StateLodgementReady  = "lodgement_ready"

	RoleOperator        = "operator"
	RoleBookkeeper      = "bookkeeper"
	RoleRegisteredAgent = "registered_agent"

	EventAssemble = "bas_assemble"
	EventTransit  = "bas_transition"
	EventSignoff  = "bas_signoff"
	EventReopen   = "bas_reopen"
	EventExport   = "bas_export"
	EventNote     = "bas_exception_note"
)

// Actor is the person taking a workflow action.
type Actor struct {
	ID              string
	Role            string
	Name            string
	TPBRegistration string
	Attested        bool
}

// CanAssemble reports whether the role may assemble or refresh.
func CanAssemble(role string) bool {
	switch role {
	case RoleOperator, RoleBookkeeper, RoleRegisteredAgent:
		return true
	default:
		return false
	}
}

// CanSubmit reports whether the role may send the workpaper for agent sign-off.
func CanSubmit(role string) bool {
	return role == RoleOperator || role == RoleBookkeeper
}

// CanSignoff reports whether the role may mark the workpaper lodgement-ready.
func CanSignoff(role string) bool {
	return role == RoleRegisteredAgent
}

// Transition applies a requested workflow move. It does not lodge.
func Transition(current domain.BASWorkflow, action string, actor Actor, ready Readiness, assembly Assembly, now time.Time) (domain.BASWorkflow, map[string]any, error) {
	if err := validateActor(actor); err != nil {
		return current, nil, err
	}
	next := current
	next.ExceptionNotes = append([]domain.BASExceptionNote{}, current.ExceptionNotes...)
	switch action {
	case "assemble":
		if !CanAssemble(actor.Role) {
			return current, nil, fmt.Errorf("only an operator, bookkeeper, or registered agent can assemble a BAS workpaper")
		}
		next.State = StateAssembled
		next.AssemblyHash = assembly.Hash
		next.AssembledAt = now.UTC().Format(time.RFC3339)
		next.Signoff = nil
		next.GSTBasis = assembly.GSTBasis
		return next, eventRecord(EventAssemble, next, actor, "assembled"), nil
	case "review":
		if !CanAssemble(actor.Role) {
			return current, nil, fmt.Errorf("only an operator, bookkeeper, or registered agent can open review")
		}
		if current.State != StateAssembled && current.State != StateInReview && current.State != StateDraft {
			return current, nil, fmt.Errorf("review starts from an assembled workpaper")
		}
		next.State = StateInReview
		return next, eventRecord(EventTransit, next, actor, "in_review"), nil
	case "submit":
		if !CanSubmit(actor.Role) {
			return current, nil, fmt.Errorf("only an operator or bookkeeper can submit for agent sign-off")
		}
		if current.State != StateAssembled && current.State != StateInReview {
			return current, nil, fmt.Errorf("submit for sign-off starts from assembled or in review")
		}
		if !ready.Ready {
			return current, nil, fmt.Errorf("resolve blocking readiness findings before submitting for sign-off")
		}
		next.State = StateReadyForSignoff
		next.SubmittedAt = now.UTC().Format(time.RFC3339)
		return next, eventRecord(EventTransit, next, actor, "ready_for_signoff"), nil
	case "signoff":
		if !CanSignoff(actor.Role) {
			return current, nil, fmt.Errorf("only a registered agent can sign off a lodgement-ready workpaper")
		}
		if current.State != StateReadyForSignoff {
			return current, nil, fmt.Errorf("sign-off starts from ready_for_signoff")
		}
		if !actor.Attested {
			return current, nil, fmt.Errorf("attestation is required")
		}
		if strings.TrimSpace(actor.TPBRegistration) == "" {
			return current, nil, fmt.Errorf("TPB registration is required")
		}
		if !ready.Ready {
			return current, nil, fmt.Errorf("blocking readiness findings prevent sign-off")
		}
		next.State = StateLodgementReady
		next.Signoff = &domain.BASSignoff{
			AgentName: actor.Name, AgentRole: RoleRegisteredAgent,
			TPBRegistration: strings.TrimSpace(actor.TPBRegistration),
			Attested:        true, PayloadSHA256: assembly.Hash, At: now.UTC().Format(time.RFC3339),
		}
		return next, eventRecord(EventSignoff, next, actor, "lodgement_ready"), nil
	case "reopen":
		if !CanAssemble(actor.Role) {
			return current, nil, fmt.Errorf("only an operator, bookkeeper, or registered agent can reopen a workpaper")
		}
		if current.State == StateDraft || current.State == "" {
			return current, nil, fmt.Errorf("there is no assembled workpaper to reopen")
		}
		next.State = StateAssembled
		next.Signoff = nil
		next.ReopenedAt = now.UTC().Format(time.RFC3339)
		return next, eventRecord(EventReopen, next, actor, "reopened"), nil
	default:
		return current, nil, fmt.Errorf("unknown workflow action")
	}
}

// InvalidateIfChanged reopens a signed or submitted workpaper when source documents change.
func InvalidateIfChanged(current domain.BASWorkflow, fingerprint string, now time.Time) (domain.BASWorkflow, map[string]any, bool) {
	if current.SourceHash == "" || current.SourceHash == fingerprint {
		return current, nil, false
	}
	if current.State != StateReadyForSignoff && current.State != StateLodgementReady && current.State != StateInReview && current.State != StateAssembled {
		return current, nil, false
	}
	next := current
	next.State = StateAssembled
	next.Signoff = nil
	next.ReopenedAt = now.UTC().Format(time.RFC3339)
	next.ReopenReason = "underlying items changed"
	next.SourceHash = fingerprint
	record := map[string]any{
		"event": EventReopen, "client_id": next.ClientID, "period_id": next.PeriodID,
		"state": next.State, "reason": next.ReopenReason, "disposition": "lodgement_ready_workpaper",
		"lodgement": "not_performed",
	}
	return next, record, true
}

func validateActor(actor Actor) error {
	if strings.TrimSpace(actor.ID) == "" && strings.TrimSpace(actor.Name) == "" {
		return fmt.Errorf("actor is required")
	}
	if tfn.ContainsTFN(actor.ID) || tfn.ContainsTFN(actor.Name) || tfn.ContainsTFN(actor.TPBRegistration) {
		return fmt.Errorf("a tax file number cannot be recorded on a BAS workflow")
	}
	return nil
}

func eventRecord(event string, wf domain.BASWorkflow, actor Actor, detail string) map[string]any {
	return map[string]any{
		"event": event, "client_id": wf.ClientID, "period_id": wf.PeriodID,
		"state": wf.State, "detail": detail, "actor_id": actor.ID, "actor_role": actor.Role,
		"actor_name": actor.Name, "assembly_hash": wf.AssemblyHash,
		"disposition": "lodgement_ready_workpaper", "lodgement": "not_performed",
	}
}

// SubjectID is the provenance key for a client period.
func SubjectID(clientID, periodID string) string {
	return "bas:" + clientID + ":" + periodID
}
