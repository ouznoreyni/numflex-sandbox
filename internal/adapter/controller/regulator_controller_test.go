package controller_test

// The regulator's surface (/api/artp/v1), outside the ARTP contract: the
// platform validates a reverse request internally (§6), the sandbox lets
// the ARTP account do it through two routes. These tests drive the real
// router end to end, as the six reverse tests beside them do.

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ouznoreyni/numflex-sandbox/internal/testsupport/routerharness"
)

const (
	pendingReversesPath = "/api/artp/v1/reverse-requests/en-attente"
)

func decisionPath(id string) string {
	return "/api/artp/v1/reverse-requests/" + id + "/decision"
}

// submitReverse submits a reverse request as orange — slice 789: YAS
// currently, ORANGE at origin — and returns its id.
func submitReverse(t *testing.T, h *routerharness.RouterHarness, msisdn string) string {
	t.Helper()
	resp, body := h.Call(http.MethodPost, "/api/gateway/v1/reverse-requests",
		h.Token("orange", "orange2026"), map[string]any{"numero": msisdn})
	require.Equal(t, http.StatusCreated, resp.StatusCode, body)
	return body["data"].(map[string]any)["id"].(string)
}

// idsOf collects the "id" of every item of a list.
func idsOf(list []any) []string {
	out := make([]string, 0, len(list))
	for _, item := range list {
		out = append(out, item.(map[string]any)["id"].(string))
	}
	return out
}

// numbersOf collects the "numero" of every item of a list.
func numbersOf(list []any) []string {
	out := make([]string, 0, len(list))
	for _, item := range list {
		out = append(out, item.(map[string]any)["numero"].(string))
	}
	return out
}

func TestRegulatorListsPendingReversesOfEveryOperator(t *testing.T) {
	h := routerharness.NewRouterHarness(t)
	fromOrange := submitReverse(t, h, "789001001")

	// Slice 779: ORANGE currently, YAS at origin — YAS submits its own.
	resp, body := h.Call(http.MethodPost, "/api/gateway/v1/reverse-requests",
		h.Token("yas", "yas2026"), map[string]any{"numero": "779001001"})
	require.Equal(t, http.StatusCreated, resp.StatusCode, body)
	fromYAS := body["data"].(map[string]any)["id"].(string)

	pending := h.List(pendingReversesPath, h.Token("artp", "artp2026"))
	require.ElementsMatch(t, []string{fromOrange, fromYAS}, idsOf(pending))
	for _, item := range pending {
		require.Equal(t, "EN_ATTENTE", item.(map[string]any)["statut"])
	}
}

func TestPendingReverseIsInNoOperatorQueue(t *testing.T) {
	h := routerharness.NewRouterHarness(t)
	submitReverse(t, h, "789001001")

	for _, account := range [][2]string{
		{"orange", "orange2026"}, {"yas", "yas2026"}, {"expresso", "expresso2026"},
	} {
		token := h.Token(account[0], account[1])
		for _, queue := range []string{"a-traiter", "a-confirmer", "a-accepter"} {
			require.NotContains(t,
				numbersOf(h.List("/api/gateway/v1/demandes/"+queue, token)),
				"789001001", account[0]+" "+queue)
		}
	}
}

func TestRegulatorValidationPutsReverseInEveryConfirmQueue(t *testing.T) {
	h := routerharness.NewRouterHarness(t)
	reverseID := submitReverse(t, h, "789001001")

	resp, body := h.Call(http.MethodPost, decisionPath(reverseID),
		h.Token("artp", "artp2026"), map[string]any{"accepte": true})
	require.Equal(t, http.StatusOK, resp.StatusCode, body)
	data := body["data"].(map[string]any)
	require.Equal(t, "VALIDE", data["statut"])
	require.NotNil(t, data["dateDecision"])
	requestID, _ := data["idDemande"].(string)
	require.NotEmpty(t, requestID)

	require.Empty(t, h.List(pendingReversesPath, h.Token("artp", "artp2026")))

	// Everyone confirms a REVERSE, recipient included — so it shows up in
	// every operator's a-confirmer, and in nobody's a-traiter.
	for _, account := range [][2]string{
		{"orange", "orange2026"}, {"yas", "yas2026"}, {"expresso", "expresso2026"},
	} {
		token := h.Token(account[0], account[1])
		toConfirm := h.List("/api/gateway/v1/demandes/a-confirmer", token)
		require.Contains(t, idsOf(toConfirm), requestID, account[0])
		require.NotContains(t, idsOf(h.List("/api/gateway/v1/demandes/a-traiter", token)),
			requestID, account[0])
	}

	// The shape of the 2026-11-23 capture: source is the current holder,
	// recipient the origin, processus and routageInfo already there.
	toConfirm := h.List("/api/gateway/v1/demandes/a-confirmer", h.Token("yas", "yas2026"))
	var demande map[string]any
	for _, item := range toConfirm {
		if item.(map[string]any)["id"] == requestID {
			demande = item.(map[string]any)
		}
	}
	require.Equal(t, "REVERSE", demande["typeDemande"])
	require.Equal(t, "CONFIRMATION", demande["etapeActuelle"])
	require.Equal(t, operatorYAS, demande["operateurSource"].(map[string]any)["id"])
	require.Equal(t, operatorOrange, demande["operateurDestinataire"].(map[string]any)["id"])
	require.Equal(t, "PREPAID", demande["processus"])
	require.Equal(t, "191", demande["routageInfo"])
}

func TestRegulatorRejectionCreatesNoRequest(t *testing.T) {
	h := routerharness.NewRouterHarness(t)
	reverseID := submitReverse(t, h, "789001001")

	resp, body := h.Call(http.MethodPost, decisionPath(reverseID),
		h.Token("artp", "artp2026"), map[string]any{"accepte": false})
	require.Equal(t, http.StatusOK, resp.StatusCode, body)
	require.Equal(t, "REJETE", body["data"].(map[string]any)["statut"])
	require.Nil(t, body["data"].(map[string]any)["idDemande"])

	var n int
	require.NoError(t, h.DB.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM demande WHERE numero = '789001001'`).Scan(&n))
	require.Zero(t, n)

	own := h.List("/api/gateway/v1/reverse-requests/mes-demandes", h.Token("orange", "orange2026"))
	require.Equal(t, "REJETE", own[0].(map[string]any)["statut"])
}

func TestRegulatorDecisionIsFinal(t *testing.T) {
	h := routerharness.NewRouterHarness(t, routerharness.ContractFidelity)
	reverseID := submitReverse(t, h, "789001001")
	token := h.Token("artp", "artp2026")

	resp, _ := h.Call(http.MethodPost, decisionPath(reverseID), token, map[string]any{"accepte": false})
	require.Equal(t, http.StatusOK, resp.StatusCode)

	_, body := h.Call(http.MethodPost, decisionPath(reverseID), token, map[string]any{"accepte": true})
	require.Equal(t, "DEMANDE_REVERSE_DEJA_TRAITEE", body["code"])

	_, body = h.Call(http.MethodPost, decisionPath("inconnu"), token, map[string]any{"accepte": true})
	require.Equal(t, "DEMANDE_NON_TROUVEE", body["code"])
}

func TestRegulatorDecisionRequiresAccepte(t *testing.T) {
	h := routerharness.NewRouterHarness(t)
	reverseID := submitReverse(t, h, "789001001")

	resp, _ := h.Call(http.MethodPost, decisionPath(reverseID),
		h.Token("artp", "artp2026"), map[string]any{})
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestOperatorRefusedOnRegulatorSurface(t *testing.T) {
	h := routerharness.NewRouterHarness(t, routerharness.ContractFidelity)
	reverseID := submitReverse(t, h, "789001001")

	resp, body := h.Call(http.MethodGet, pendingReversesPath, h.Token("orange", "orange2026"), nil)
	require.Equal(t, http.StatusForbidden, resp.StatusCode)
	require.Equal(t, "ACCES_INTERDIT", body["code"])

	resp, _ = h.Call(http.MethodPost, decisionPath(reverseID),
		h.Token("yas", "yas2026"), map[string]any{"accepte": true})
	require.Equal(t, http.StatusForbidden, resp.StatusCode)
}

func TestRegulatorRefusedOnGateway(t *testing.T) {
	h := routerharness.NewRouterHarness(t, routerharness.ContractFidelity)

	_, body := h.Call(http.MethodGet, "/api/gateway/v1/demandes/a-confirmer",
		h.Token("artp", "artp2026"), nil)
	require.Equal(t, "OPERATEUR_NON_TROUVE", body["code"])

	_, body = h.Call(http.MethodPost, "/api/gateway/v1/reverse-requests",
		h.Token("artp", "artp2026"), map[string]any{"numero": "789001001"})
	require.Equal(t, "OPERATEUR_NON_TROUVE", body["code"])
}

// TestReverseCarriesSubscriberOfLastPorting: the answer to POST
// /reverse-requests carries typeAbonne, prenom, nom and numeroPiece
// (capture of 2026-11-23) — the subscriber of the porting that brought the
// number to its current holder.
func TestReverseCarriesSubscriberOfLastPorting(t *testing.T) {
	h := routerharness.NewRouterHarness(t)
	ctx := context.Background()
	finished := time.Now().AddDate(0, -8, 0)

	_, err := h.DB.Pool.Exec(ctx, `
		INSERT INTO demande (id, numero, type_abonne, type_demande, statut_demande,
		       etape_actuelle, statut_etape_actuel, operateur_source_id,
		       operateur_destinataire_id, createur_operateur_id, processus,
		       date_demande, date_debut_etape, date_finalisation)
		VALUES ('porting-789001002', '789001002', 'PARTICULIER', 'PORTAGE', 'TERMINE',
		       'COMPLETION', 'TERMINE', $1, $2, $2, 'POSTPAID', $3, $3, $3)`,
		operatorOrange, operatorYAS, finished)
	require.NoError(t, err)
	_, err = h.DB.Pool.Exec(ctx, `
		INSERT INTO demande_numero (demande_id, numero, statut)
		VALUES ('porting-789001002', '789001002', 'TERMINE')`)
	require.NoError(t, err)
	_, err = h.DB.Pool.Exec(ctx, `
		INSERT INTO demande_client (demande_id, prenom, nom, numero_piece)
		VALUES ('porting-789001002', 'MOUHAMADOU LAMINE', 'MBENGUE', '1758199901522')`)
	require.NoError(t, err)

	resp, body := h.Call(http.MethodPost, "/api/gateway/v1/reverse-requests",
		h.Token("orange", "orange2026"), map[string]any{"numero": "789001002"})
	require.Equal(t, http.StatusCreated, resp.StatusCode, body)
	data := body["data"].(map[string]any)
	require.Equal(t, "PARTICULIER", data["typeAbonne"])
	require.Equal(t, "MOUHAMADOU LAMINE", data["prenom"])
	require.Equal(t, "MBENGUE", data["nom"])
	require.Equal(t, "1758199901522", data["numeroPiece"])

	// The REVERSE Demande inherits the porting's process.
	_, body = h.Call(http.MethodPost, decisionPath(data["id"].(string)),
		h.Token("artp", "artp2026"), map[string]any{"accepte": true})
	var process string
	require.NoError(t, h.DB.Pool.QueryRow(ctx,
		`SELECT processus FROM demande WHERE id = $1`,
		body["data"].(map[string]any)["idDemande"]).Scan(&process))
	require.Equal(t, "POSTPAID", process)
}

// A number the registry knows no porting for has no subscriber to freeze:
// the four fields are there, and null.
func TestReverseWithoutKnownPortingRendersNullSubscriber(t *testing.T) {
	h := routerharness.NewRouterHarness(t)
	_, body := h.Call(http.MethodPost, "/api/gateway/v1/reverse-requests",
		h.Token("orange", "orange2026"), map[string]any{"numero": "789001001"})
	data := body["data"].(map[string]any)
	for _, field := range []string{"typeAbonne", "prenom", "nom", "numeroPiece"} {
		v, present := data[field]
		require.True(t, present, field)
		require.Nil(t, v, field)
	}
}
