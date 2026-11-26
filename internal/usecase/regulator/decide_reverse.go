package regulator

import (
	"context"

	"github.com/ouznoreyni/numflex-sandbox/internal/entity"
	"github.com/ouznoreyni/numflex-sandbox/internal/usecase/platform"
	"github.com/ouznoreyni/numflex-sandbox/internal/usecase/port"
)

// DecideReverseInput carries POST /api/artp/v1/reverse-requests/{id}/decision.
type DecideReverseInput struct {
	ReverseID string
	Accepted  bool
}

// DecideReverseBoundary is the interface a controller drives.
type DecideReverseBoundary interface {
	Execute(ctx context.Context, in DecideReverseInput) (port.ReverseView, *entity.Fault)
}

// DecideReverseInteractor implements DecideReverseBoundary.
type DecideReverseInteractor struct {
	reverse port.ReverseGateway
	uow     port.UnitOfWork
	ids     port.IDGenerator
	clock   port.Clock
}

// NewDecideReverse wires an interactor against its dependencies.
func NewDecideReverse(
	reverse port.ReverseGateway, uow port.UnitOfWork, ids port.IDGenerator, clock port.Clock,
) *DecideReverseInteractor {
	return &DecideReverseInteractor{reverse: reverse, uow: uow, ids: ids, clock: clock}
}

// Execute validates or rejects a reverse request still EN_ATTENTE.
//
// Validation creates the REVERSE Demande directly at CONFIRMATION: only
// from then on does it appear in every operator's a-confirmer queue — never
// while the reverse request waits. Rejection creates nothing.
//
// platform.ValidateReverse and platform.RejectReverse are silent no-ops on
// a request no longer EN_ATTENTE (the engine's auto-validation may race
// this call). The status is therefore checked both before the act, to
// answer a plain second decision, and after it, to catch the race.
func (i *DecideReverseInteractor) Execute(
	ctx context.Context, in DecideReverseInput,
) (port.ReverseView, *entity.Fault) {
	before, found, err := i.reverse.Get(ctx, in.ReverseID)
	if err != nil {
		return port.ReverseView{}, entity.InternalError("reading the reverse request")
	}
	if !found {
		return port.ReverseView{}, entity.ReverseRequestNotFound()
	}
	if before.Status != "EN_ATTENTE" {
		return port.ReverseView{}, entity.ReverseRequestAlreadyDecided(before.Status)
	}

	want := "REJETE"
	if in.Accepted {
		want = "VALIDE"
		err = platform.ValidateReverse(ctx, i.uow, i.ids, i.clock, in.ReverseID)
	} else {
		err = platform.RejectReverse(ctx, i.uow, in.ReverseID)
	}
	if err != nil {
		return port.ReverseView{}, entity.FaultFrom(err)
	}

	after, found, err := i.reverse.Get(ctx, in.ReverseID)
	if err != nil || !found {
		return port.ReverseView{}, entity.InternalError("re-reading the reverse request")
	}
	if after.Status != want {
		return port.ReverseView{}, entity.ReverseRequestAlreadyDecided(after.Status)
	}
	return after, nil
}
