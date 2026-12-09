package scope

import "context"

// ErrandPrincipal comes from the authenticated execution's current submission.
type ErrandPrincipal struct {
	ErrandID, AttemptID, AllocationToken, ExecutionID, SubmissionID string
}
type errandPrincipalKey struct{}

func WithErrandPrincipal(ctx context.Context, p ErrandPrincipal) context.Context {
	return context.WithValue(ctx, errandPrincipalKey{}, p)
}
func ErrandPrincipalFromContext(ctx context.Context) (ErrandPrincipal, bool) {
	p, ok := ctx.Value(errandPrincipalKey{}).(ErrandPrincipal)
	return p, ok && p.ErrandID != "" && p.AttemptID != "" && p.AllocationToken != "" && p.ExecutionID != "" && p.SubmissionID != ""
}
