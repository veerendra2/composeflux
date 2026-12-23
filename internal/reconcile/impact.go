package reconcile

import "github.com/veerendra2/composeflux/pkg/gitrepo"

const (
	reasonChanged   = "changed"
	reasonRetry     = "retry"
	reasonNew       = "new"
	reasonUnhealthy = "unhealthy"
	reasonForce     = "force"
	reasonDrifted   = "drifted"
)

// stackState is what the host and the pending Git Sync say about one stack.
type stackState struct {
	exists       bool
	healthy      bool
	retry        bool
	retryBuild   bool
	force        bool
	drifted      bool
	buildsImages bool
}

// decideChangeImpact decides whether a stack must be deployed and rebuilt.
// Precedence: retry, new, unhealthy, force, Git changes, then drift. Git
// changes can still add a rebuild to a retried stack.
func decideChangeImpact(state stackState, changedPaths map[string]gitrepo.ChangeAction, deps stackDependencies) changeImpact {
	impact := changeImpact{reason: reasonChanged}
	switch {
	case state.retry:
		impact.deploy = true
		impact.build = state.retryBuild || state.force
		impact.reason = reasonRetry
	case !state.exists:
		impact.deploy, impact.build, impact.reason = true, true, reasonNew
	case !state.healthy:
		impact.deploy, impact.build, impact.reason = true, true, reasonUnhealthy
	case state.force:
		impact.deploy, impact.build, impact.reason = true, true, reasonForce
	}
	if len(changedPaths) > 0 && (state.retry || !impact.deploy) {
		if changed := deps.impact(changedPaths); changed.deploy {
			impact.deploy = true
			impact.build = impact.build || changed.build
			impact.matches = changed.matches
		}
	}
	if state.drifted && !impact.deploy {
		impact.deploy = true
		impact.build = state.buildsImages
		impact.reason = reasonDrifted
	}
	return impact
}
