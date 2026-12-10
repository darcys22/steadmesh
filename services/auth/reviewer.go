package auth

import (
	"context"
	"strings"
)

// Reviewer accepts only a human identity whose token was issued for this
// endpoint. The active connector policy authorizes that identity per action.
func (a *TokenReview) Reviewer(ctx context.Context, token string) (string, error) {
	r, err := a.review(ctx, token, []string{"steadmesh-approval"})
	if err != nil {
		return "", err
	}
	if r.username == "" || strings.HasPrefix(r.username, "system:") {
		return "", ErrForbidden
	}
	return r.username, nil
}
