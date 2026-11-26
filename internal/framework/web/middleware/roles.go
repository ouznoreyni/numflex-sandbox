package middleware

import (
	"github.com/gin-gonic/gin"

	"github.com/ouznoreyni/numflex-sandbox/internal/adapter/presenter"
	"github.com/ouznoreyni/numflex-sandbox/internal/entity"
)

// RequireOperator runs after Authenticate and refuses an account that acts
// for no operator — the regulator's. Every operator route reads
// caller.OperatorID; an empty one would make each of them answer for
// nobody. The refusal is entity.OperatorNotFound(), whose message ("Votre
// compte n'est pas associé à un opérateur") states exactly the case.
func RequireOperator(p presenter.Presenter) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !CallerFrom(c).IsOperator() {
			render(c, p.Failure(entity.OperatorNotFound(), c.Request.URL.Path))
			return
		}
		c.Next()
	}
}

// RequireRegulator runs after Authenticate and refuses every account but
// the regulator's (ROLE_ARTP).
func RequireRegulator(p presenter.Presenter) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !CallerFrom(c).HasRole(entity.AuthorityARTP) {
			render(c, p.Failure(entity.RegulatorOnly(), c.Request.URL.Path))
			return
		}
		c.Next()
	}
}
