package api

import (
	"fmt"
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

// hiddenOwnerMessage is the refusal for a caller who may not learn which app holds the domain.
func hiddenOwnerMessage(domain string) string {
	// ref: 8f2b5593ebb7
	return fmt.Sprintf("domain %q is already in use by another app; pick another domain", domain)
}

// hiddenAppLabel stands in for an app the caller may not read.
const hiddenAppLabel = "another app"

// appCanSee is the caller's app visibility; it fails closed, so an unresolved caller sees nothing.
func (rt *Router) appCanSee(r *http.Request) func(string) bool {
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		return nil
	}
	return canSee
}

// visibleAppLabel is label when canSee shows app, else a generic one; a nil canSee sees nothing.
func visibleAppLabel(canSee func(string) bool, app, label string) string {
	if canSee == nil || !canSee(app) {
		return hiddenAppLabel
	}
	return label
}

// domainTakenMessage names the owning app only to a caller who can read it, and fails closed.
func (rt *Router) domainTakenMessage(r *http.Request, taken *store.ErrDomainTaken) string {
	return domainTakenText(rt.appCanSee(r), taken)
}

// domainTakenText is domainTakenMessage for work with no request: a nil canSee always hides the owner.
func domainTakenText(canSee func(string) bool, taken *store.ErrDomainTaken) string {
	if taken.Reason != "" || taken.Owner == store.StandaloneDomainOwner {
		return taken.Error()
	}
	if canSee == nil || !canSee(taken.Owner) {
		return hiddenOwnerMessage(taken.Domain)
	}
	return taken.Error()
}
