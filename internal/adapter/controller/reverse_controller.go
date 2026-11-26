package controller

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/ouznoreyni/numflex-sandbox/internal/adapter/presenter"
	"github.com/ouznoreyni/numflex-sandbox/internal/entity"
	"github.com/ouznoreyni/numflex-sandbox/internal/usecase/port"
	"github.com/ouznoreyni/numflex-sandbox/internal/usecase/reverse"
)

// ReverseController is the interface-adapter for guide §6's two routes:
// POST /reverse-requests and GET /reverse-requests/mes-demandes.
type ReverseController struct {
	submit  reverse.SubmitReverseRequestBoundary
	listOwn reverse.ListOwnReverseRequestsBoundary
	pres    presenter.Presenter
	// clock formats dateDemande — see CreationController's own clock field
	// for why this is the controller's job, not the presenter's.
	clock port.Clock
}

// NewReverseController wires a controller against the two boundaries, a
// presenter and a clock.
func NewReverseController(
	submit reverse.SubmitReverseRequestBoundary,
	listOwn reverse.ListOwnReverseRequestsBoundary,
	p presenter.Presenter,
	clock port.Clock,
) *ReverseController {
	return &ReverseController{submit: submit, listOwn: listOwn, pres: p, clock: clock}
}

// reverseViewDTO serializes a reverse request per guide §6, widened by the
// 2026-11-23 capture: {id, numero, statut, dateDemande, operateur{id,nom},
// typeAbonne, prenom, nom, numeroPiece}. A subscriber field the registry
// could not resolve renders null.
func reverseViewDTO(ctx context.Context, clk port.Clock, v port.ReverseView) map[string]any {
	return map[string]any{
		"id":          v.ID,
		"numero":      v.MSISDN,
		"statut":      v.Status,
		"dateDemande": renderedInstant(ctx, clk, v.RequestDate),
		"operateur":   map[string]any{"id": v.OperatorID, "nom": v.OperatorName},
		"typeAbonne":  nullable(v.Subscriber.Type),
		"prenom":      nullable(v.Subscriber.FirstName),
		"nom":         nullable(v.Subscriber.LastName),
		"numeroPiece": nullable(v.Subscriber.IDNumber),
	}
}

// nullable renders an empty string as JSON null.
func nullable(v string) any {
	if v == "" {
		return nil
	}
	return v
}

type reverseRequestBody struct {
	MSISDN string `json:"numero"`
}

// Submit handles POST /reverse-requests.
func (ctl *ReverseController) Submit(c *gin.Context) {
	var req reverseRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		render(c, ctl.pres.Failure(entity.InvalidJSONFormat(), c.Request.URL.Path))
		return
	}
	if !msisdnPattern.MatchString(req.MSISDN) {
		render(c, ctl.pres.Failure(entity.Validation(entity.FieldFault{
			ObjectName: "reverseRequestDTO", Field: "numero",
			Message: "doit correspondre à \"^[0-9]{9}$\"",
		}), c.Request.URL.Path))
		return
	}

	view, fault := ctl.submit.Execute(c.Request.Context(), reverse.SubmitReverseRequestInput{
		MSISDN: req.MSISDN,
	})
	if fault != nil {
		render(c, ctl.pres.Failure(fault, c.Request.URL.Path))
		return
	}
	render(c, ctl.pres.Success(http.StatusCreated, "Demande de reverse soumise avec succès",
		reverseViewDTO(c.Request.Context(), ctl.clock, view)))
}

// Own handles GET /reverse-requests/mes-demandes.
func (ctl *ReverseController) Own(c *gin.Context) {
	page := parseQueryInt(c, "page", 0)
	size := parseQueryInt(c, "size", 20)

	caller := port.CallerFromContext(c.Request.Context())
	views, fault := ctl.listOwn.Execute(c.Request.Context(), caller.OperatorID, page, size)
	if fault != nil {
		render(c, ctl.pres.Failure(fault, c.Request.URL.Path))
		return
	}

	out := make([]map[string]any, 0, len(views))
	for _, v := range views {
		out = append(out, reverseViewDTO(c.Request.Context(), ctl.clock, v))
	}
	render(c, ctl.pres.Success(http.StatusOK, "Demandes de reverse récupérées avec succès", out))
}
