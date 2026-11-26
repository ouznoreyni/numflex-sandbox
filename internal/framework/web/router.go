package web

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/ouznoreyni/numflex-sandbox/internal/framework/web/middleware"
)

// GatewayPrefix is the root of the 33 routes of the ARTP contract.
const GatewayPrefix = "/api/gateway/v1"

// SandboxPrefix carries what the real platform does not have. It is
// deliberately distinct from GatewayPrefix: the sandbox's promise is that
// /api/gateway/v1 exposes exactly the 33 routes of the ARTP contract, and a
// sandbox convenience must not slip in among them. A client switching its
// baseUrl to the ARTP therefore loses only what it knows does not exist
// there.
const SandboxPrefix = "/api/sandbox/v1"

// RegulatorPrefix carries the ARTP's own acts that the contract keeps
// outside the gateway (§6): listing the reverse requests EN_ATTENTE, and
// validating or rejecting one. Distinct from GatewayPrefix for the same
// reason as SandboxPrefix, and reserved to the regulator's account
// (ROLE_ARTP).
const RegulatorPrefix = "/api/artp/v1"

// GuardGatewayPrefix wires authenticate as a global middleware, guarded by
// prefix, rather than as a group middleware: Gin only runs a group's
// middleware for a route actually registered in that group, but a
// non-contract path under GatewayPrefix must answer the same 401 as a valid
// path — exactly like a Spring Security filter, which runs before route
// resolution rather than after it. The comparison is on whole segments —
// equal to GatewayPrefix, or GatewayPrefix followed by "/" — so that a
// neighbouring path like /api/gateway/v1extra, or a future
// /api/gateway/v10, is not captured: a Spring Security filter is declared
// "/api/gateway/v1/**", which requires the slash and would never match
// those paths either.
func GuardGatewayPrefix(authenticate gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		if path != GatewayPrefix && !strings.HasPrefix(path, GatewayPrefix+"/") {
			c.Next()
			return
		}
		authenticate(c)
	}
}

// NewRouter declares EXACTLY the 33 routes of the ARTP contract, plus the
// two authentication routes, the two sandbox routes and the regulator's two. No health, metrics or debug route: the sandbox
// must present the same surface as the real platform. Moved from
// internal/api/router.go (Task 18): internal/api is deleted, and this
// package — additive since the commit that introduced NewEngine,
// GuardGatewayPrefix and the middleware package — becomes the router
// actually served.
func NewRouter(d *Deps) *gin.Engine {
	// Before everything else, authentication included: a CORS preflight goes
	// out without a token. Every origin is allowed, with nothing to
	// configure, and no route of its own is registered — see
	// middleware.AllowCORS.
	r := NewEngine(d.Cfg, middleware.AllowCORS(), middleware.TrackWrittenTimestamps())

	// Task 10: both /api/authenticate routes are a controller delegating to
	// AuthenticateInteractor and DescribeCallerInteractor, and authentication
	// itself is middleware.Authenticate, wired here for the first time:
	// postgres.UserGateway, the piece it was missing, appears in
	// authController/authenticator (auth.go). Built once, like otpCtrl below.
	authCtrl := d.authController()
	authenticate := d.authenticator()

	r.POST("/api/authenticate", authCtrl.PostAuthenticate)
	r.GET("/api/authenticate", authenticate, authCtrl.GetAuthenticate)

	// Authentication is wired as a global middleware guarded by prefix, rather
	// than as a group middleware — see GuardGatewayPrefix's own doc comment.
	r.Use(GuardGatewayPrefix(authenticate))

	// The regulator's account authenticates like any other but belongs to no
	// operator: every gateway route would answer for nobody. Refused here,
	// guarded by the same prefix, right after authentication.
	requireOperator := middleware.RequireOperator(d.presenter())
	r.Use(GuardGatewayPrefix(requireOperator))

	g := r.Group(GatewayPrefix)

	// Task 11: the five reference-data routes — a controller delegating to
	// five pass-through interactors, each a plain relay to ReferenceGateway (a
	// reference list has no business rule to apply). Built once here, like
	// otpCtrl and authCtrl.
	refCtrl := d.referenceController()
	g.GET("/operateurs", refCtrl.Operators)
	g.GET("/motifs-rejet", refCtrl.RejectionReasons)
	g.GET("/types-demande", refCtrl.RequestTypes)
	g.GET("/processus", refCtrl.Processes)
	g.GET("/types-incident", refCtrl.IncidentTypes)

	// Task 9: otp/send and otp/verify — a controller that does nothing beyond
	// binding the request, validating the MSISDN's shape and delegating to the
	// interactor. Built once here, as the eleven controllers to come are:
	// cmd/server/main.go always supplies a *Deps whose DB is a real
	// *persistence.DB (never nil), so nothing keeps this construction from
	// happening when the router is built rather than on every request.
	otpCtrl := d.otpController()
	g.POST("/otp/send", otpCtrl.Send)
	g.POST("/otp/verify", otpCtrl.Verify)

	// Task 12: the three request-creation routes — a controller delegating to
	// three interactors, the first use-case consumer of port.UnitOfWork. Built
	// once here, like the four controllers before it.
	creationCtrl := d.creationController()
	g.POST("/demandes/particulier", creationCtrl.Individual)
	g.POST("/demandes/entreprise", creationCtrl.Enterprise)
	g.POST("/demandes/restitution", creationCtrl.Restitution)

	// Task 12: the seven read queues — a controller delegating to seven
	// interactors, each resolving ids through QueryGateway then their view
	// through RequestGateway.Get (already built for creation). Built once
	// here, like the five controllers before it.
	queryCtrl := d.queryController()
	g.GET("/demandes/mes-demandes", queryCtrl.Own)
	g.GET("/demandes/a-accepter", queryCtrl.ToAccept)
	g.GET("/demandes/a-accepter/:id", queryCtrl.ToAcceptDetail)
	g.GET("/demandes/a-traiter", queryCtrl.ToProcess)
	g.GET("/demandes/a-traiter/:id", queryCtrl.ToProcessDetail)
	g.GET("/demandes/a-confirmer", queryCtrl.ToConfirm)
	g.GET("/demandes/a-confirmer/:id", queryCtrl.ToConfirmDetail)
	g.GET("/demandes/deja-confirmees", queryCtrl.AlreadyConfirmed)
	g.GET("/demandes/in", queryCtrl.In)
	g.GET("/demandes/out", queryCtrl.Out)

	// Task 14: both acceptance routes — a controller delegating to
	// AcceptRequestInteractor and AcceptFleetRequestInteractor, both above the
	// same RequestGateway creation and reading use. Built once here, like the
	// six controllers before it.
	acceptCtrl := d.acceptanceController()
	g.POST("/demandes/acceptation", acceptCtrl.Accept)
	g.POST("/demandes/:id/acceptation", acceptCtrl.AcceptFleet)

	// Task 15: confirmation, processing and cancellation — a controller
	// delegating to three interactors (internal/usecase/porting), above the
	// same RequestGateway the seven controllers before it use, plus
	// ConfirmationGateway for the one write specific to confirmation. Built
	// once here, like those seven.
	portingCtrl := d.portingController()
	g.POST("/demandes/a-confirmer", portingCtrl.Confirmation)
	g.POST("/demandes/traitement", portingCtrl.Process)
	g.POST("/demandes/:id/annuler", portingCtrl.Cancel)

	// Task 16: the six incident routes (§7.12) — a controller delegating to
	// three interactors (internal/usecase/incident), shared by the gateway and
	// internal families, above an IncidentGateway. Built once here, like the
	// eight controllers before it.
	incidentCtrl := d.incidentController()
	g.POST("/incidents/gateway", incidentCtrl.DeclareGateway)
	g.POST("/incidents/interne", incidentCtrl.DeclareInternal)
	g.POST("/incidents/gateway/:id/resoudre", incidentCtrl.ResolveGateway)
	g.POST("/incidents/interne/:id/resoudre", incidentCtrl.ResolveInternal)
	g.GET("/incidents/gateway/mes-incidents", incidentCtrl.OwnGateway)
	g.GET("/incidents/interne/mes-incidents", incidentCtrl.OwnInternal)

	// Task 16: both reverse routes (§6) — a controller delegating to two
	// interactors (internal/usecase/reverse), above a NumberGateway (the same
	// shape creationController uses) and a ReverseGateway. Built once here,
	// like the nine controllers before it. No cancellation route: the guide
	// excludes it explicitly for a reverse.
	reverseCtrl := d.reverseController()
	g.POST("/reverse-requests", reverseCtrl.Submit)
	g.GET("/reverse-requests/mes-demandes", reverseCtrl.Own)

	// Outside the gateway, and outside the ARTP contract: reading the
	// registry's ranges, and purging the test data. Authentication here is a
	// group middleware rather than the prefix guard above: there is no reason
	// to imitate the Spring filter on a surface the platform does not own, so
	// an unknown path under /api/sandbox/v1 should indeed answer 404 rather
	// than 401.
	//
	// The range count answers "which numbers exist" — those a request has
	// written, a porting registering an unknown number at its source. The purge is
	// what makes a scenario replayable, restoring the registry for every
	// number it frees. Both are mounted unconditionally: a sandbox whose
	// reset button waits for an environment variable is a sandbox nobody
	// resets.
	sandboxCtrl := d.sandboxController()
	sb := r.Group(SandboxPrefix, authenticate, requireOperator)
	sb.GET("/numeros/tranches", sandboxCtrl.Ranges)
	sb.DELETE("/demandes", sandboxCtrl.Purge)

	// The regulator's surface, outside the ARTP contract like the sandbox's:
	// the platform validates a reverse request internally (§6). Here the
	// ARTP account does it through two routes. A reverse request EN_ATTENTE
	// lives only in reverse_request: no operator queue (a-traiter,
	// a-confirmer) shows it until a validation creates its REVERSE Demande,
	// directly at CONFIRMATION.
	regulatorCtrl := d.regulatorController()
	artp := r.Group(RegulatorPrefix, authenticate, middleware.RequireRegulator(d.presenter()))
	artp.GET("/reverse-requests/en-attente", regulatorCtrl.Pending)
	artp.POST("/reverse-requests/:id/decision", regulatorCtrl.Decide)

	// The documentation, outside the gateway and outside the contract, like
	// /api/sandbox/v1 above. No flag gates it: the folder's presence does.
	// The standalone image ships docs/, so the page is there; the
	// scratch-based runtime image ships none, so the same binary registers
	// nothing and answers 404 — the platform's exact surface, with no
	// configuration to remember. DOCS_ENABLED=false forces it off everywhere.
	//
	// Serving it here rather than behind a reverse proxy is deliberate. A
	// proxy in front would stamp Server and Connection on all 33 contract
	// responses, which today carry exactly three headers — Content-Type,
	// Date, Content-Length. Fidelity on those responses outweighs the
	// three extra rows in this route table.
	if dir, ok := resolveDocsDir(d.Cfg.DocsDir); ok && d.Cfg.Docs {
		for _, f := range []string{"swagger.html", "openapi.yaml", "openapi.json"} {
			path := filepath.Join(dir, f)
			r.GET("/"+f, func(c *gin.Context) { c.File(path) })
		}
	}

	return r
}

// resolveDocsDir walks up from the working directory looking for name, the
// same way persistence.MigrationsDir finds the schema: the server is started
// from /app in the image but from a package directory under test, and both
// must agree on where the folder is. An empty name disables the lookup
// outright.
func resolveDocsDir(name string) (string, bool) {
	if name == "" {
		return "", false
	}
	if filepath.IsAbs(name) {
		st, err := os.Stat(name)
		return name, err == nil && st.IsDir()
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", false
	}
	for i := 0; i < 8; i++ {
		candidate := filepath.Join(dir, name)
		if st, err := os.Stat(candidate); err == nil && st.IsDir() {
			return candidate, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", false
}
