package controller

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/ouznoreyni/numflex-sandbox/internal/adapter/presenter"
	"github.com/ouznoreyni/numflex-sandbox/internal/entity"
	"github.com/ouznoreyni/numflex-sandbox/internal/usecase/port"
	"github.com/ouznoreyni/numflex-sandbox/internal/usecase/regulator"
)

// RegulatorController is the interface-adapter for the regulator's two
// routes, outside the ARTP contract: GET /api/artp/v1/reverse-requests/en-attente
// and POST /api/artp/v1/reverse-requests/{id}/decision. The router mounts
// them behind ROLE_ARTP.
type RegulatorController struct {
	pending regulator.ListPendingReversesBoundary
	decide  regulator.DecideReverseBoundary
	pres    presenter.Presenter
	clock   port.Clock
}

// NewRegulatorController wires a controller against the two boundaries, a
// presenter and a clock.
func NewRegulatorController(
	pending regulator.ListPendingReversesBoundary,
	decide regulator.DecideReverseBoundary,
	p presenter.Presenter,
	clock port.Clock,
) *RegulatorController {
	return &RegulatorController{pending: pending, decide: decide, pres: p, clock: clock}
}

// regulatorReverseDTO is the gateway's reverse request shape, plus what
// only the regulator sees: when it decided, and the REVERSE Demande its
// validation created.
func regulatorReverseDTO(ctx context.Context, clk port.Clock, v port.ReverseView) map[string]any {
	out := reverseViewDTO(ctx, clk, v)
	out["dateDecision"] = nil
	if v.DecisionDate != nil {
		out["dateDecision"] = renderedInstant(ctx, clk, *v.DecisionDate)
	}
	out["idDemande"] = nullable(v.RequestID)
	return out
}

// Pending handles GET /api/artp/v1/reverse-requests/en-attente.
func (ctl *RegulatorController) Pending(c *gin.Context) {
	page := parseQueryInt(c, "page", 0)
	size := parseQueryInt(c, "size", 20)

	views, fault := ctl.pending.Execute(c.Request.Context(), page, size)
	if fault != nil {
		render(c, ctl.pres.Failure(fault, c.Request.URL.Path))
		return
	}

	out := make([]map[string]any, 0, len(views))
	for _, v := range views {
		out = append(out, regulatorReverseDTO(c.Request.Context(), ctl.clock, v))
	}
	render(c, ctl.pres.Success(http.StatusOK,
		"Demandes de reverse en attente récupérées avec succès", out))
}

type reverseDecisionBody struct {
	Accepted *bool `json:"accepte"`
}

// Decide handles POST /api/artp/v1/reverse-requests/{id}/decision, body
// {"accepte": true|false} — the same field /demandes/acceptation uses.
func (ctl *RegulatorController) Decide(c *gin.Context) {
	var req reverseDecisionBody
	if err := c.ShouldBindJSON(&req); err != nil {
		render(c, ctl.pres.Failure(entity.InvalidJSONFormat(), c.Request.URL.Path))
		return
	}
	if req.Accepted == nil {
		render(c, ctl.pres.Failure(entity.Validation(entity.FieldFault{
			ObjectName: "reverseDecisionDTO", Field: "accepte",
			Message: "ne doit pas être nul",
		}), c.Request.URL.Path))
		return
	}

	view, fault := ctl.decide.Execute(c.Request.Context(), regulator.DecideReverseInput{
		ReverseID: c.Param("id"), Accepted: *req.Accepted,
	})
	if fault != nil {
		render(c, ctl.pres.Failure(fault, c.Request.URL.Path))
		return
	}

	message := "Demande de reverse rejetée"
	if *req.Accepted {
		message = "Demande de reverse validée : demande REVERSE créée à l'étape CONFIRMATION"
	}
	render(c, ctl.pres.Success(http.StatusOK, message,
		regulatorReverseDTO(c.Request.Context(), ctl.clock, view)))
}
