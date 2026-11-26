// Package regulator holds the ARTP's own acts on a reverse request, exposed
// by the sandbox on /api/artp/v1 to the regulator's account (ROLE_ARTP):
// listing the requests still EN_ATTENTE, and validating or rejecting one.
//
// The real platform takes this decision internally, outside the API
// gateway (§6). These routes are the sandbox's stand-in for it, next to
// cmd/artp and REVERSE_AUTO_VALIDATION_SECONDS; all three end in the same
// platform.ValidateReverse and platform.RejectReverse, so they never drift
// apart.
//
// May import: the standard library, internal/entity, internal/usecase/port
// and internal/usecase/platform.
package regulator
