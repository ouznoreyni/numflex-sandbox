package regulator

import (
	"context"

	"github.com/ouznoreyni/numflex-sandbox/internal/entity"
	"github.com/ouznoreyni/numflex-sandbox/internal/usecase/port"
)

// ListPendingReversesBoundary is the interface a controller drives for
// GET /api/artp/v1/reverse-requests/en-attente.
type ListPendingReversesBoundary interface {
	Execute(ctx context.Context, page, size int) ([]port.ReverseView, *entity.Fault)
}

// ListPendingReversesInteractor implements ListPendingReversesBoundary.
type ListPendingReversesInteractor struct {
	reverse port.ReverseGateway
}

// NewListPendingReverses wires an interactor against its dependency.
func NewListPendingReverses(reverse port.ReverseGateway) *ListPendingReversesInteractor {
	return &ListPendingReversesInteractor{reverse: reverse}
}

// Execute lists every operator's reverse requests still EN_ATTENTE, oldest
// first, paginated like GET /reverse-requests/mes-demandes.
func (i *ListPendingReversesInteractor) Execute(
	ctx context.Context, page, size int,
) ([]port.ReverseView, *entity.Fault) {
	ids, err := i.reverse.Pending(ctx, page, size)
	if err != nil {
		return nil, entity.InternalError("reading the pending reverse requests")
	}

	out := make([]port.ReverseView, 0, len(ids))
	for _, id := range ids {
		view, found, err := i.reverse.Get(ctx, id)
		if err != nil {
			return nil, entity.InternalError("reading a reverse request")
		}
		if found {
			out = append(out, view)
		}
	}
	return out, nil
}
