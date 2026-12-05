package platformimport

import (
	"encoding/json"
	"reflect"
	"strings"
)

// recordRoute ties one source API route to the type the importer decodes it into.
type recordRoute struct {
	pattern string
	typ     reflect.Type
}

func route[T any](pattern string) recordRoute {
	// ref: 438e362e252c
	return recordRoute{pattern: pattern, typ: reflect.TypeOf((*T)(nil)).Elem()}
}

type recordRenderPage[T any] []map[string]T

// recordRoutes lists each platform's routes, most specific first. "{}" matches one path segment.
func recordRoutes(p Platform) []recordRoute {
	switch p {
	case Coolify:
		return []recordRoute{
			route[[]coolifyProject]("/api/v1/projects"),
			route[[]coolifyEnvironment]("/api/v1/projects/{}/environments"),
			route[coolifyEnvResources]("/api/v1/projects/{}/{}"),
			route[[]coolifyServer]("/api/v1/servers"),
			route[[]coolifyDatabaseDetail]("/api/v1/databases"),
			route[[]coolifyBackup]("/api/v1/databases/{}/backups"),
			route[coolifyServiceDetail]("/api/v1/services/{}"),
			route[[]coolifyEnvVar]("/api/v1/services/{}/envs"),
			route[[]coolifyEnvVar]("/api/v1/applications/{}/envs"),
			route[coolifyStorages]("/api/v1/applications/{}/storages"),
			route[[]coolifyTask]("/api/v1/applications/{}/scheduled-tasks"),
		}
	case Dokploy:
		return []recordRoute{
			route[[]dokployProject]("/api/project.all"),
			route[dokployApp]("/api/application.one"),
			route[dokployCompose]("/api/compose.one"),
			route[[]dokployDestination]("/api/destination.all"),
			route[[]dokployNotification]("/api/notification.all"),
		}
	case CapRover:
		return []recordRoute{route[struct {
			Status      int    `json:"status"`
			Description string `json:"description"`
			Data        struct {
				AppDefinitions []caproverDefinition `json:"appDefinitions"`
				RootDomain     string               `json:"rootDomain"`
			} `json:"data"`
		}]("/api/v2/user/apps/appDefinitions")}
	case Heroku:
		return []recordRoute{
			route[[]herokuApp]("/apps"),
			route[map[string]string]("/apps/{}/config-vars"),
			route[[]herokuProcess]("/apps/{}/formation"),
			route[[]herokuDomain]("/apps/{}/domains"),
			route[[]herokuAddon]("/apps/{}/addons"),
		}
	case Vercel:
		return []recordRoute{
			route[struct {
				Projects   []vercelProject  `json:"projects"`
				Pagination vercelPagination `json:"pagination"`
			}]("/v10/projects"),
			route[struct {
				Envs []vercelEnv `json:"envs"`
			}]("/v10/projects/{}/env"),
			route[struct {
				Domains    []vercelDomain   `json:"domains"`
				Pagination vercelPagination `json:"pagination"`
			}]("/v9/projects/{}/domains"),
		}
	case Render:
		return []recordRoute{
			route[[]struct {
				Service renderService `json:"service"`
				Cursor  string        `json:"cursor"`
			}]("/services"),
			route[[]struct {
				Postgres renderPostgres `json:"postgres"`
				Cursor   string         `json:"cursor"`
			}]("/postgres"),
			route[[]struct {
				KeyValue renderKeyValue `json:"keyValue"`
				Cursor   string         `json:"cursor"`
			}]("/key-value"),
			route[[]struct {
				EnvVar renderEnvVar `json:"envVar"`
				Cursor string       `json:"cursor"`
			}]("/services/{}/env-vars"),
			route[[]struct {
				CustomDomain renderDomain `json:"customDomain"`
				Cursor       string       `json:"cursor"`
			}]("/services/{}/custom-domains"),
		}
	default:
		return nil
	}
}

// matchRoute finds the route for a request path. basePrefix paths of the source URL are not part of it.
func matchRoute(routes []recordRoute, path string) (recordRoute, bool) {
	got := strings.Split(strings.Trim(path, "/"), "/")
	for _, r := range routes {
		want := strings.Split(strings.Trim(r.pattern, "/"), "/")
		if len(want) != len(got) {
			continue
		}
		ok := true
		for i := range want {
			if want[i] != "{}" && want[i] != got[i] {
				ok = false
				break
			}
		}
		if ok {
			return r, true
		}
	}
	return recordRoute{}, false
}

var unmarshalerType = reflect.TypeOf((*json.Unmarshaler)(nil)).Elem()

// shapeType strips pointers and returns nil for types whose JSON shape the importer does not fix.
func shapeType(t reflect.Type) reflect.Type {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil || t.Kind() == reflect.Interface || t == reflect.TypeOf(json.RawMessage(nil)) || reflect.PointerTo(t).Implements(unmarshalerType) {
		return nil
	}
	return t
}

// jsonFields returns a struct's JSON field names, embedded structs flattened.
func jsonFields(t reflect.Type) map[string]reflect.Type {
	out := map[string]reflect.Type{}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if f.Anonymous && name == "" && f.Type.Kind() == reflect.Struct {
			for k, v := range jsonFields(f.Type) {
				out[k] = v
			}
			continue
		}
		if !f.IsExported() || name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		out[name] = f.Type
	}
	return out
}

// lookupField matches a key the way encoding/json does: exact first, then ignoring case.
func lookupField(fields map[string]reflect.Type, key string) (string, reflect.Type, bool) {
	if t, ok := fields[key]; ok {
		return key, t, true
	}
	for name, t := range fields {
		if strings.EqualFold(name, key) {
			return name, t, true
		}
	}
	return "", nil, false
}
