package api

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/connhub"
	"github.com/glincker/levelrail/internal/store"
)

// connectionViewer answers "may this caller read the connection" for one
// request, resolving the cloud account and backup target rules at most once.
type connectionViewer struct {
	rt *Router
	r  *http.Request
	// accounts maps every cloud account id to whether the caller may view it.
	accounts map[string]bool
	backups  *bool
}

func (rt *Router) newConnectionViewer(r *http.Request) *connectionViewer {
	// ref: dcecc108993a
	return &connectionViewer{rt: rt, r: r}
}

// readable is the scope rule plus the rules of the page that owns the kind, so
// the hub never shows a row that page would hide.
func (v *connectionViewer) readable(c connhub.Connection) (bool, error) {
	ok, err := v.rt.connectionInScope(v.r, c)
	if err != nil || !ok {
		return false, err
	}
	switch c.Kind {
	case connhub.KindCloudAccount:
		if err := v.loadAccounts(); err != nil {
			return false, err
		}
		return v.accounts[strings.TrimPrefix(c.Ref, store.ConnectionRefCloudAccount)], nil
	case connhub.KindNodeProvider:
		// The provider row and its default account hold one secret, so the row must not bypass the account's grants.
		if err := v.loadAccounts(); err != nil {
			return false, err
		}
		visible, exists := v.accounts[store.DefaultCloudAccountID(c.Provider)]
		return visible || !exists, nil
	case connhub.KindBackup:
		return v.backupsVisible()
	}
	return true, nil
}

func (v *connectionViewer) loadAccounts() error {
	if v.accounts != nil {
		return nil
	}
	st, ok := v.rt.cloudAcctStore()
	if !ok {
		v.accounts = map[string]bool{}
		return nil
	}
	all, err := st.ListCloudAccounts(v.r.Context(), "")
	if err != nil {
		return fmt.Errorf("connection access: list cloud accounts: %w", err)
	}
	visible, err := v.rt.cloudAccountVisible(v.r, st, all)
	if err != nil {
		return fmt.Errorf("connection access: filter cloud accounts: %w", err)
	}
	accounts := make(map[string]bool, len(all))
	for _, a := range all {
		accounts[a.ID] = false
	}
	for _, a := range visible {
		accounts[a.ID] = true
	}
	v.accounts = accounts
	return nil
}

func (v *connectionViewer) backupsVisible() (bool, error) {
	if v.backups == nil {
		hidden, err := v.rt.backupTargetsHidden(v.r)
		if err != nil {
			return false, fmt.Errorf("connection access: backup targets: %w", err)
		}
		visible := !hidden
		v.backups = &visible
	}
	return *v.backups, nil
}
