package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/ouznoreyni/numflex-sandbox/internal/usecase/port"
)

// ReverseGateway is the Postgres implementation of port.ReverseGateway. Its
// methods carry the SQL that used to live in the deleted
// internal/api/reverse.go, unchanged.
type ReverseGateway struct {
	db Querier
}

// NewReverseGateway returns a gateway bound to db — a pool for Get and Own,
// or a transaction handed out by the unit of work for Create.
func NewReverseGateway(db Querier) *ReverseGateway {
	return &ReverseGateway{db: db}
}

func (g *ReverseGateway) Create(ctx context.Context, in port.ReverseCreateInput) error {
	sub := in.Subscriber
	_, err := g.db.Exec(ctx,
		`INSERT INTO reverse_request
		   (id, numero, operateur_id, statut, date_demande,
		    type_abonne, prenom, nom, numero_piece, processus)
		 VALUES ($1,$2,$3,'EN_ATTENTE',$4,$5,$6,$7,$8,$9)`,
		in.ID, in.MSISDN, in.OperatorID, in.RequestDate,
		nullIfEmpty(sub.Type), nullIfEmpty(sub.FirstName), nullIfEmpty(sub.LastName),
		nullIfEmpty(sub.IDNumber), nullIfEmpty(sub.Process))
	return err
}

// nullIfEmpty writes an empty subscriber field as NULL: a number the
// registry knows no porting for has no subscriber to freeze.
func nullIfEmpty(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

// Get reads a reverse request back — moved from the deleted
// internal/api/reverse.go's reverseRequestDTO, widened with the subscriber
// frozen at submission and the regulator's decision.
func (g *ReverseGateway) Get(ctx context.Context, id string) (port.ReverseView, bool, error) {
	v := port.ReverseView{ID: id}
	var subType, firstName, lastName, idNumber, requestID *string
	err := g.db.QueryRow(ctx, `
		SELECT rr.numero, rr.statut, rr.date_demande, op.id, op.nom,
		       rr.type_abonne, rr.prenom, rr.nom, rr.numero_piece,
		       rr.date_decision, rr.demande_id
		  FROM reverse_request rr
		  JOIN operateur op ON op.id = rr.operateur_id
		 WHERE rr.id = $1`, id).
		Scan(&v.MSISDN, &v.Status, &v.RequestDate, &v.OperatorID, &v.OperatorName,
			&subType, &firstName, &lastName, &idNumber, &v.DecisionDate, &requestID)
	if errors.Is(err, pgx.ErrNoRows) {
		return port.ReverseView{}, false, nil
	}
	if err != nil {
		return port.ReverseView{}, false, err
	}
	v.Subscriber = port.ReverseSubscriber{
		Type: deref(subType), FirstName: deref(firstName),
		LastName: deref(lastName), IDNumber: deref(idNumber),
	}
	v.RequestID = deref(requestID)
	return v, true, nil
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// Own lists, paginated and in chronological order, operatorID's own reverse
// requests — moved verbatim from the deleted internal/api/reverse.go's
// idsReverseRequests.
func (g *ReverseGateway) Own(ctx context.Context, operatorID string, page, size int) ([]string, error) {
	rows, err := g.db.Query(ctx,
		`SELECT id FROM reverse_request
		  WHERE operateur_id = $1
		  ORDER BY date_demande
		  LIMIT $2 OFFSET $3`, operatorID, size, page*size)
	if err != nil {
		return nil, err
	}
	return scanIDs(rows)
}

// Pending lists, paginated and in chronological order, every reverse
// request still EN_ATTENTE, whatever its operator — the regulator's queue.
func (g *ReverseGateway) Pending(ctx context.Context, page, size int) ([]string, error) {
	rows, err := g.db.Query(ctx,
		`SELECT id FROM reverse_request
		  WHERE statut = 'EN_ATTENTE'
		  ORDER BY date_demande
		  LIMIT $1 OFFSET $2`, size, page*size)
	if err != nil {
		return nil, err
	}
	return scanIDs(rows)
}

// SubscriberOf reads the subscriber of msisdn's last completed porting,
// through demande_numero so a fleet member resolves as well as a
// particulier's sole number. An excluded fleet member was never ported by
// that request, hence NOT dn.exclu.
func (g *ReverseGateway) SubscriberOf(ctx context.Context, msisdn string) (port.ReverseSubscriber, bool, error) {
	var subType string
	var firstName, lastName, idNumber, process *string
	err := g.db.QueryRow(ctx, `
		SELECT d.type_abonne, c.prenom, c.nom, c.numero_piece, d.processus
		  FROM demande_numero dn
		  JOIN demande d ON d.id = dn.demande_id
		  LEFT JOIN demande_client c ON c.demande_id = d.id
		 WHERE dn.numero = $1 AND NOT dn.exclu
		   AND d.type_demande = 'PORTAGE' AND d.statut_demande = 'TERMINE'
		 ORDER BY d.date_finalisation DESC NULLS LAST, d.date_demande DESC
		 LIMIT 1`, msisdn).
		Scan(&subType, &firstName, &lastName, &idNumber, &process)
	if errors.Is(err, pgx.ErrNoRows) {
		return port.ReverseSubscriber{}, false, nil
	}
	if err != nil {
		return port.ReverseSubscriber{}, false, err
	}
	return port.ReverseSubscriber{
		Type: subType, FirstName: deref(firstName), LastName: deref(lastName),
		IDNumber: deref(idNumber), Process: deref(process),
	}, true, nil
}

// LockPending reads a reverse request with a row lock — moved from the
// deleted internal/engine/reverse.go's ValidateReverse, whose own SELECT ...
// FOR UPDATE opened every validation directly against a *pgx.Tx, widened
// with the subscriber frozen at submission.
func (g *ReverseGateway) LockPending(ctx context.Context, id string) (port.LockedReverse, error) {
	var r port.LockedReverse
	var subType, process *string
	err := g.db.QueryRow(ctx,
		`SELECT numero, operateur_id, statut, type_abonne, processus
		   FROM reverse_request WHERE id = $1 FOR UPDATE`,
		id).Scan(&r.MSISDN, &r.OperatorID, &r.Status, &subType, &process)
	r.Subscriber.Type = deref(subType)
	r.Subscriber.Process = deref(process)
	return r, err
}

// MarkValidated records that id was validated into requestID — moved
// verbatim from ValidateReverse's own final tx.Exec.
func (g *ReverseGateway) MarkValidated(ctx context.Context, id, requestID string, now time.Time) error {
	_, err := g.db.Exec(ctx,
		`UPDATE reverse_request SET statut='VALIDE', date_decision=$2, demande_id=$3
		  WHERE id = $1`, id, now, requestID)
	return err
}

// Reject marks id REJETE without creating any Demande — moved verbatim from
// the deleted internal/engine/reverse.go's RejectReverse.
func (g *ReverseGateway) Reject(ctx context.Context, id string) error {
	_, err := g.db.Exec(ctx,
		`UPDATE reverse_request SET statut='REJETE', date_decision=now()
		  WHERE id = $1 AND statut = 'EN_ATTENTE'`, id)
	return err
}

// CurrentOperatorFor reads a number's current holder — the one field
// ValidateReverse needs from the registry, kept here (rather than on
// NumberGateway) so it stays inside the same transaction as LockPending's
// own lock.
func (g *ReverseGateway) CurrentOperatorFor(ctx context.Context, msisdn string) (string, error) {
	var currentOperator string
	err := g.db.QueryRow(ctx,
		`SELECT operateur_actuel_id FROM numero WHERE msisdn = $1`, msisdn).Scan(&currentOperator)
	return currentOperator, err
}

// OverdueForAutoValidation lists the ids EN_ATTENTE for more than
// delaySeconds — validerReversesAutomatiquement's own SELECT, moved
// verbatim.
func (g *ReverseGateway) OverdueForAutoValidation(ctx context.Context, delaySeconds float64) ([]string, error) {
	rows, err := g.db.Query(ctx,
		`SELECT id FROM reverse_request
		  WHERE statut = 'EN_ATTENTE' AND date_demande + make_interval(secs => $1) <= now()`,
		delaySeconds)
	if err != nil {
		return nil, err
	}
	return scanIDs(rows)
}
