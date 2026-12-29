package api

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/search"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// searchPrefixConnection covers instance wide lists; Name is "<kind>:<id>".
	searchPrefixConnection = "searchconn:"
	// searchPrefixBucket carries the bound apps, comma separated, or searchNoOwner.
	searchPrefixBucket = "searchbucket:"
)

func (rt *Router) connectionSearchProviders() []search.Provider {
	// ref: f28cb971e805
	return []search.Provider{
		funcProvider{search.KindBucket, rt.bucketSearchDocs},
		funcProvider{search.KindChannel, rt.channelSearchDocs},
		funcProvider{search.KindRegistryLogin, rt.registryLoginSearchDocs},
		funcProvider{search.KindGitConnection, rt.gitConnectionSearchDocs},
		funcProvider{search.KindModel, rt.modelSearchDocs},
	}
}

// Names only throughout: endpoints, hosts, URLs and keys are never indexed.
func connectionDoc(kind search.Kind, id, title, body, ability, href string) search.Doc {
	ref := string(kind) + ":" + id
	return search.Doc{
		Ref: ref, Kind: kind, Title: searchSafeTitle(title), Body: body,
		Prefix: searchPrefixConnection, Name: ref, Ability: ability, Href: href,
	}
}

func (rt *Router) bucketSearchDocs(ctx context.Context) ([]search.Doc, error) {
	if rt.storage == nil || rt.storage.Buckets == nil {
		return nil, nil
	}
	bindings, err := rt.storage.Buckets.ListStorageBucketBindings(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("list bucket bindings: %w", err)
	}
	apps := bucketAppsByID(bindings)
	buckets, err := rt.storage.Buckets.ListStorageBuckets(ctx)
	if err != nil {
		return nil, fmt.Errorf("list buckets: %w", err)
	}
	var out []search.Doc
	for _, b := range buckets {
		if b.Purpose == store.StorageBucketPurposeAssets || b.Name == "" {
			continue
		}
		names := make([]string, 0, len(apps[b.ID]))
		for _, a := range apps[b.ID] {
			names = append(names, a.AppName)
		}
		slices.Sort(names)
		out = append(out, search.Doc{
			Ref: "bucket:" + b.ID, Kind: search.KindBucket, Title: searchSafeTitle(b.Name), Body: "storage bucket",
			Prefix: searchPrefixBucket, Name: cmp.Or(strings.Join(names, ","), searchNoOwner), Ability: AbilityRead, Href: "/storage",
		})
	}
	return out, nil
}

func (rt *Router) channelSearchDocs(ctx context.Context) ([]search.Doc, error) {
	if rt.notificationChannels == nil {
		return nil, nil
	}
	list, err := rt.notificationChannels.ListNotificationChannels(ctx)
	if err != nil {
		return nil, fmt.Errorf("list notification channels: %w", err)
	}
	var out []search.Doc
	for _, c := range list {
		if c.Name == "" {
			continue
		}
		out = append(out, connectionDoc(search.KindChannel, c.ID, c.Name, "notification channel "+string(c.Kind),
			AbilityRead, "/settings/notification-channels"))
	}
	return out, nil
}

func (rt *Router) registryLoginSearchDocs(ctx context.Context) ([]search.Doc, error) {
	if rt.registryCredentials == nil {
		return nil, nil
	}
	list, err := rt.registryCredentials.ListRegistryCredentials(ctx)
	if err != nil {
		return nil, fmt.Errorf("list registry credentials: %w", err)
	}
	var out []search.Doc
	for _, c := range list {
		if c.Name == "" {
			continue
		}
		out = append(out, connectionDoc(search.KindRegistryLogin, c.ID, c.Name, "registry login",
			AbilityRead, "/settings/registry-credentials"))
	}
	return out, nil
}

func (rt *Router) gitConnectionSearchDocs(ctx context.Context) ([]search.Doc, error) {
	if rt.gitConns == nil {
		return nil, nil
	}
	list, err := rt.gitConns.ListGitConnections(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("list git connections: %w", err)
	}
	var out []search.Doc
	for _, c := range list {
		title := cmp.Or(c.Label, c.AccountName, c.Provider)
		if title == "" {
			continue
		}
		out = append(out, connectionDoc(search.KindGitConnection, c.ID, title,
			strings.TrimSpace("git connection "+c.Provider+" "+c.AccountName),
			AbilityReadSensitive, "/settings/git-connections"))
	}
	return out, nil
}

func (rt *Router) modelSearchDocs(ctx context.Context) ([]search.Doc, error) {
	if rt.models == nil {
		return nil, nil
	}
	list, err := rt.models.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list models: %w", err)
	}
	out := make([]search.Doc, 0, len(list))
	for _, v := range list {
		out = append(out, connectionDoc(search.KindModel, v.Model.Name, v.Model.Name, "model",
			AbilityRead, "/models/"+v.Model.Name))
	}
	return out, nil
}

// connectionAllowed mirrors the list routes: the base ability, no tenants, and any Deny on the item.
func (a *searchAuthorizer) connectionAllowed(name, ability string) bool {
	return !a.tenant() && hasAbility(a.abilities, ability) && authorizeResource(a.abilities, a.policies, ability, name)
}

// searchBucketAllowed applies the bucket list's own per app check.
func (a *searchAuthorizer) searchBucketAllowed(apps, ability string) bool {
	if a.tenant() || !hasAbility(a.abilities, ability) {
		return false
	}
	var refs []bucketAppRef
	if apps != searchNoOwner {
		for _, n := range strings.Split(apps, ",") {
			refs = append(refs, bucketAppRef{AppName: n})
		}
	}
	ok, err := a.rt.bucketAllowed(a.r, refs, ability)
	if err != nil {
		a.rt.logger.Warn("api: search: resolve bucket visibility failed", slog.String("error", err.Error()))
		return false
	}
	return ok
}
