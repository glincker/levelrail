package spec

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// nsParams are the parameter names that carry a secrets namespace on a Manager method.
var nsParams = map[string]bool{"serviceName": true, "serviceNames": true, "from": true, "to": true, "app": true, "namespace": true}

// guardFuncs are the calls that refuse a reserved name for the expression passed to them.
var guardFuncs = map[string]bool{"AppNamespace": true, "IsReservedName": true, "ReservedNameCovers": true, "refuseReservedApp": true, "loadRevealApp": true}

type nsMethod struct {
	arity int
	pos   []int
}

// managerNamespaceMethods derives, from internal/secrets, every exported Manager method that takes a namespace.
func managerNamespaceMethods(t *testing.T) map[string]nsMethod {
	t.Helper()
	fset := token.NewFileSet()
	paths, err := filepath.Glob("../secrets/*.go")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]nsMethod{}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, perr := parser.ParseFile(fset, path, nil, 0)
		if perr != nil {
			t.Fatal(perr)
		}
		{
			for _, d := range f.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok || fd.Recv == nil || !fd.Name.IsExported() || len(fd.Recv.List) != 1 {
					continue
				}
				if types.ExprString(fd.Recv.List[0].Type) != "*Manager" {
					continue
				}
				m := nsMethod{}
				i := 0
				for _, p := range fd.Type.Params.List {
					for _, n := range p.Names {
						if nsParams[n.Name] {
							m.pos = append(m.pos, i)
						}
						i++
					}
				}
				m.arity = i
				if len(m.pos) > 0 {
					out[fd.Name.Name] = m
				}
			}
		}
	}
	return out
}

// namespaceAllowlist names the call sites whose namespace is not routed through the reserved name guard, each with why it is safe.
// Key is "path under internal:function".
var namespaceAllowlist = map[string]string{ //nolint:gosec // call site names, not credentials
	"api/app_connection_check.go:managedCheckConn":                       "database namespace, loaded only after authorizeDatabaseRefs",
	"api/database_password_copies.go:startPasswordCopyScan":              `namespace is a stored database's own name; the database API refuses reserved names at create`,
	"api/database_password_copies.go:databasePasswordChangedAt":          `namespace is a stored database's own name; the database API refuses reserved names at create`,
	"api/database_sql_schedule_run.go:sqlScheduleTarget":                 `namespace is a stored database's own name; the database API refuses reserved names at create`,
	"backup/major_upgrade_mysql.go:password":                             `namespace is a stored database's own name; the database API refuses reserved names at create`,
	"dbrotate/service.go:staged":                                         `namespace is a stored database's own name; the database API refuses reserved names at create`,
	"api/secret_reuse.go:addSharedMembers":                               `namespace is server built organization-env/, project-env/ or environment-env/ plus a stored id`,
	"api/secret_reuse_plan.go:sharedValueIs":                             `namespace is server built organization-env/, project-env/ or environment-env/ plus a stored id`,
	"api/secret_reuse_share.go:applySecretShare":                         `namespace is server built organization-env/, project-env/ or environment-env/ plus a stored id`,
	"api/tracking_sync.go:sweepTrackingKeys":                             `namespaces are listed by the tracking-connection/ prefix, never taken from a request`,
	"reconcile/application/released_settings.go:Exists":                  `a pass-through to the resolver; the namespace is the stored service name of the app being reconciled`,
	"reconcile/application/released_settings.go:Resolve":                 `a pass-through to the resolver; the namespace is the stored service name of the app being reconciled`,
	"api/domain_moves_run.go:loadWrite":                                  `namespace is a stored app name from the move record; a guard here would block moves of older apps with such a name`,
	"api/domain_moves_run.go:keepWrite":                                  `namespace is a stored app name from the move record; a guard here would block moves of older apps with such a name`,
	"api/tls_export.go:resolveExportPair":                                "namespaces come from the stored record or are server built tls-library/<id>/ and domain-tls-cert/<host>; routes are root only",
	"api/tls_library.go:writeTLSLibrarySecrets":                          "namespaces come from the stored record or are server built tls-library/<id>/ and domain-tls-cert/<host>; routes are root only",
	"api/tls_library.go:eraseTLSLibrarySecrets":                          "namespaces come from the stored record or are server built tls-library/<id>/ and domain-tls-cert/<host>; routes are root only",
	"api/tls_library_swap.go:tlsLibraryChain":                            "namespaces come from the stored record or are server built tls-library/<id>/ and domain-tls-cert/<host>; routes are root only",
	"api/tls_rotate.go:tlsRotateSecretChain":                             "namespaces come from the stored record or are server built tls-library/<id>/ and domain-tls-cert/<host>; routes are root only",
	"api/ups.go:handleGetUPS":                                            `namespace is the constant "ups-settings", which is in the reserved list`,
	"api/ups.go:handleSetUPSPassword":                                    `namespace is the constant "ups-settings", which is in the reserved list`,
	"api/ups.go:UPSPassword":                                             `namespace is the constant "ups-settings", which is in the reserved list`,
	"hubs/rotate.go:Apply":                                               `namespace is a hub SecretService constant (cloudflare-hub, hetzner-hub, digitalocean-hub, aws-hub), each in the reserved list`,
	"backup/agent_files.go:Head":                                         "a restic snapshot lookup, not a secrets call",
	"reconcile/objectstorage/controller.go:ensureKeyPair":                `namespace is "object-storage/root" or "backup-target/<id>"; the slash means no app name can take it`,
	"api/compose_revisions.go:saveComposeVariables":                      `namespace is "_cp/compose-variables/<app>"; the slash and underscore mean no app or stack name can take it`,
	"api/compose_revisions.go:loadComposeVariables":                      `namespace is "_cp/compose-variables/<app>"; the slash and underscore mean no app or stack name can take it`,
	"api/compose_revisions.go:dropComposeVariables":                      `namespace is "_cp/compose-variables/<app>"; the slash and underscore mean no app or stack name can take it`,
	"api/connection_profiles.go:profileWire":                             `namespace is "connection-profile/<name>"; the slash means no app name can take it`,
	"api/connection_profiles.go:profileSecretsFor":                       `namespace is "connection-profile/<name>"; the slash means no app name can take it`,
	"api/connection_profiles.go:storeImportedSecrets":                    `namespace is "connection-profile/<name>"; the slash means no app name can take it`,
	"api/provider_pool_adopt.go:LoadKey":                                 `namespace is the constant "node-provider/provider-pool-adoption"; the slash means no app name can take it`,
	"api/provider_pool_adopt.go:SaveKey":                                 `namespace is the constant "node-provider/provider-pool-adoption"; the slash means no app name can take it`,
	"dbsleep/links.go:secret":                                            "app names are checked in indirect; the other namespaces are control plane shared env layers",
	"api/app_health_score.go:healthScoreSecrets":                         "called from a handler that refuses a reserved app name first (refuseReservedApp or loadRevealApp)",
	"api/app_import_run.go:rollbackAppImportItem":                        "acts only on a live app this import session created (label import/session equals the session id)",
	"api/apps_compose.go:flush":                                          "REVIEW: app or service scoped, creation names go through the store name guard; this site has no own guard",
	"api/apps_compose.go:generateComposeSecret":                          "REVIEW: app or service scoped, creation names go through the store name guard; this site has no own guard",
	"api/apps_compose.go:rollback":                                       "deletes only the derived name-key namespaces this same deploy admitted under admitComposeNamespaces and wrote moments earlier",
	"api/apps_compose.go:pruneStaleComposeSecretFiles":                   "touches only members of the previous deploy of the stack",
	"api/apps_compose.go:storeComposeSecretFiles":                        "stack-svc names pass admitComposeNamespaces and authorizeServiceNames, and the store guard",
	"api/apps_create.go:handleCreateApp":                                 "ValidateServiceName, appNameFree under lockAppName before SetValueGuarded, store repeats the name checks",
	"api/apps_delete.go:parkAppSecrets":                                  "under the name lock, copies the deleted app's own namespace to a slashed deleted-app key",
	"api/apps_delete.go:removeAppCredentials":                            "under the name lock, deletes only the deleted app's own namespace",
	"api/name_admission.go:dropUnsavedSecrets":                           "deletes only values this request wrote for names admitNewServiceName admitted, and only while the name has no service row",
	"api/apps_multi.go:handleDeploySpec":                                 "every derived service name and single_service_name passes admitNewServiceName under lockAppName before SetValueGuarded, and unsaved values are dropped",
	"api/cloud_do_oauth.go:loadDOOAuthBundle":                            "namespace is cloud-account/<id> or node-provider/<provider>, always slashed",
	"api/cloud_do_oauth.go:saveDOOAuthBundle":                            "namespace is cloud-account/<id> or node-provider/<provider>, always slashed",
	"api/database_cache_access.go:applyCacheAccessAtCreate":              "database namespace: database names are checked by the store name guard, not the app guard",
	"api/database_credentials_reveal.go:handleRevealDatabaseCredentials": "database namespace: database names are checked by the store name guard, not the app guard",
	"api/database_health_source.go:PoolerSaturation":                     "database namespace: database names are checked by the store name guard, not the app guard",
	"api/database_public_access.go:handleSetDatabasePublicAccess":        "database namespace: database names are checked by the store name guard, not the app guard",
	"api/database_tls_toggle.go:storeDragonflyPassword":                  "database namespace: database names are checked by the store name guard, not the app guard",
	"api/database_tls_toggle.go:handleSetDatabaseTLSEnabled":             "database namespace: database names are checked by the store name guard, not the app guard",
	"api/database_viewer.go:clickhouseReaderPassword":                    "database namespace: database names are checked by the store name guard, not the app guard",
	"api/databases.go:databaseTLSEnabled":                                "database namespace: database names are checked by the store name guard, not the app guard",
	"api/databases.go:databaseTLSStatuses":                               "database namespace: database names are checked by the store name guard, not the app guard",
	"api/domain_tls_cert.go:rollbackTLSCert":                             "namespace is domain-tls-cert/<domain>, always slashed, root only route",
	"api/domain_tls_cert.go:snapshotTLSCert":                             "namespace is domain-tls-cert/<domain>, always slashed, root only route",
	"api/email_providers.go:readSlots":                                   "namespace is email-settings or email-settings/<id>, root only routes",
	"api/email_providers.go:writeSlots":                                  "namespace is email-settings or email-settings/<id>, root only routes",
	"api/env_apply.go:buildEnvPlan":                                      "called from a handler that refuses a reserved app name first (refuseReservedApp or loadRevealApp)",
	"api/env_bound.go:boundDatabaseURL":                                  "called from a handler that refuses a reserved app name first (refuseReservedApp or loadRevealApp)",
	"api/env_bound.go:boundDatabaseValue":                                "called from a handler that refuses a reserved app name first (refuseReservedApp or loadRevealApp)",
	"api/env_reveal.go:resolveRevealValue":                               "called from a handler that refuses a reserved app name first (refuseReservedApp or loadRevealApp)",
	"api/env_revisions.go:diffEnvRevisions":                              "called from a handler that refuses a reserved app name first (refuseReservedApp or loadRevealApp)",
	"api/env_revisions.go:snapshotEnvRevision":                           "called from a handler that refuses a reserved app name first (refuseReservedApp or loadRevealApp)",
	"api/git_connection_health.go:readGitOAuthState":                     "namespace is git-conn/<id>, minted server side, always slashed",
	"api/k8s_clusters.go:handleConnectK8sCluster":                        "namespace is the cluster secrets key plus /pull, always slashed",
	"api/k8s_clusters.go:handleDisconnectK8sCluster":                     "namespace is the cluster secrets key plus /pull, always slashed",
	"api/k8s_pull_secrets.go:handleAddK8sPullSecret":                     "namespace is the cluster secrets key plus /pull, always slashed",
	"api/k8s_pull_secrets.go:handleDeleteK8sPullSecret":                  "namespace is the cluster secrets key plus /pull, always slashed",
	"api/k8s_pull_secrets.go:handleListK8sPullSecrets":                   "namespace is the cluster secrets key plus /pull, always slashed",
	"api/k8s_pull_secrets.go:loadK8sPullSecret":                          "namespace is the cluster secrets key plus /pull, always slashed",
	"api/apps_models.go:revokeAttachedKey":                               "AST false positive, the call is models.Service.ListKeys, not a secrets call",
	"api/mail_groups_api.go:audience":                                    "AST false positive, the call is mailgroups.Resolve, not a secrets call",
	"api/mail_mailboxes.go:AdminPassword":                                "the instance mail app's own namespace, store name guard ran at its creation",
	"api/migration_hub_receipt.go:buildHubConnection":                    "REVIEW: app or service scoped, creation names go through the store name guard; this site has no own guard",
	"api/models_keys.go:handleListModelKeys":                             "called from a handler that refuses a reserved app name first (refuseReservedApp or loadRevealApp)",
	"api/platform_import.go:CreateApp":                                   "appNameFree (the new-name check behind admitNewServiceName) runs under lockAppName before SetValueGuarded, and unsaved values are dropped",
	"api/secret_rotate_value.go:handleRotateSecretValue":                 "called from a handler that refuses a reserved app name first (refuseReservedApp or loadRevealApp)",
	"api/secrets.go:applySecretBuildTime":                                "called from a handler that refuses a reserved app name first (refuseReservedApp or loadRevealApp)",
	"api/shared_env_rotate.go:handleRotateSharedEnvSecret":               "namespaces come from the project, environment and organization env key helpers: a fixed slashed prefix plus an id, and app names cannot contain a slash (store TestSharedEnvNamespacesNeverReserved)",
	"api/shared_env_rotate.go:sharedKeyState":                            "namespaces come from the project, environment and organization env key helpers: a fixed slashed prefix plus an id, and app names cannot contain a slash (store TestSharedEnvNamespacesNeverReserved)",
	"api/shared_env_rotate.go:sharedSetValue":                            "namespaces come from the project, environment and organization env key helpers: a fixed slashed prefix plus an id, and app names cannot contain a slash (store TestSharedEnvNamespacesNeverReserved)",
	"api/shared_env_rotate.go:sharedValue":                               "namespaces come from the project, environment and organization env key helpers: a fixed slashed prefix plus an id, and app names cannot contain a slash (store TestSharedEnvNamespacesNeverReserved)",
	"api/shared_env_secrets.go:handleSetSharedEnvSecret":                 "namespaces are project-env/, environment-env/ or organization-env/ plus an id, always slashed",
	"api/shared_env_secrets.go:sharedSecretUnchanged":                    "namespaces are project-env/, environment-env/ or organization-env/ plus an id, always slashed",
	"cloudconn/oracle.go:OpenOracleSealed":                               "credential_ref is set only by root connection routes",
	"cloudconn/oracle.go:SealOracleSecret":                               "constant _cloud-oracle namespace, written only by a root route",
	"dbrotate/service.go:Preview":                                        "database namespace: database names are checked by the store name guard, not the app guard",
	"dbrotate/service.go:Rotate":                                         "database namespace: database names are checked by the store name guard, not the app guard",
	"dbrotate/service.go:commit":                                         "database namespace: database names are checked by the store name guard, not the app guard",
	"dbrotate/service.go:dropPending":                                    "database namespace: database names are checked by the store name guard, not the app guard",
	"dbrotate/service.go:settle":                                         "database namespace: database names are checked by the store name guard, not the app guard",
	"deploy/files.go:dropStaleFileSecrets":                               "only deletes slots of the previously saved record of the same service, so no new namespace is written",
	"deploy/files.go:dropUnsavedFileSecrets":                             "deletes only slots persistFileSecrets just wrote after the NameAdmitter (admitNewServiceName) passed, for a service with no saved record",
	"deploy/files.go:persistFileSecrets":                                 "the pipeline NameAdmitter (api admitNewServiceName) runs before the first file secret slot is written, and unsaved slots are dropped",
	"deployurls/guard.go:Exists":                                         "ParentSecrets.owner refuses a reserved or database-named parent and fails closed on store errors",
	"deployurls/guard.go:Resolve":                                        "ParentSecrets.owner refuses a reserved or database-named parent and fails closed on store errors",
	"models/usage.go:Usage":                                              "AST false positive, the call is models.Service.ListKeys, not a secrets call",
	"preview/manager.go:process":                                         "AST false positive, the call is the preview Resolver.Resolve, not a secrets call",
	"reconcile/application/controller.go:databaseTLSEnabled":             "database namespace: database names are checked by the store name guard, not the app guard",
	"reconcile/application/controller.go:resolveDatabaseField":           "database namespace: database names are checked by the store name guard, not the app guard",
	"reconcile/application/controller.go:resolveDatabasePassword":        "database namespace: database names are checked by the store name guard, not the app guard",
	"reconcile/application/controller.go:resolveIntegrationField":        "database namespace: database names are checked by the store name guard, not the app guard",
	"reconcile/application/controller.go:resolveRedisPassword":           "database namespace: database names are checked by the store name guard, not the app guard",
	"reconcile/database/pg_copy.go:replPassword":                         "database namespace: database names are checked by the store name guard, not the app guard",
	"reconcile/database/pg_copy_primary.go:deleteSecret":                 "database namespace: database names are checked by the store name guard, not the app guard",
	"reconcile/database/pg_copy_primary.go:ensureReadLogin":              "database namespace: database names are checked by the store name guard, not the app guard",
	"reconcile/database/pg_copy_primary.go:storedPassword":               "database namespace: database names are checked by the store name guard, not the app guard",
	"reconcile/database/pg_copy_read.go:ReadLogin":                       "database namespace: database names are checked by the store name guard, not the app guard",
	"secretconn/service.go:checkRef":                                     "credential_ref is root only (AbilityRoot on every secret connection write), refuses _cp and secretconnections",
	"secretconn/service.go:rowCredential":                                "credential_ref is root only (AbilityRoot on every secret connection write), refuses _cp and secretconnections",
	"secrets/controlplane.go:MigrateKey":                                 "copies only control plane key shapes from fixed reserved names into _cp and never overwrites",
	"secrets/namespace_copy.go:CopyNamespace":                            "fixed deleted-app/ prefix, name reserved during the undo window, restore rechecks name and team auth under the name lock",
	"sharedenv/resolver.go:mergeSecrets":                                 "namespace is the app's own project or environment, every writer authorizes through authorizeRefs or validateProjectID",
	"api/connection_secret.go:loadConnection":                            "callers pass only _cp/ constants or _cp/bmc/<node id>, the slash means no app name can take it",
	"api/connection_secret.go:saveConnection":                            "callers pass only _cp/ constants or _cp/bmc/<node id>, the slash means no app name can take it",
	"api/connection_secret.go:deleteConnectionSecret":                    "callers pass only _cp/ constants or _cp/bmc/<node id>, the slash means no app name can take it",
	"api/deploy_gates.go:handlePutExternalGate":                          "namespace is deploy-gate:<app>, app names cannot contain a colon",
	"api/deploy_gates.go:handleDeleteExternalGate":                       "namespace is deploy-gate:<app>, app names cannot contain a colon",
	"api/deploy_gates.go:askExternalGate":                                "namespace is deploy-gate:<app>, app names cannot contain a colon",
	"api/network_devices_snmp.go:handleSaveDeviceSNMP":                   "namespace is netdevice-snmp:<id>, app names cannot contain a colon",
	"api/network_devices_snmp.go:removeDeviceSNMP":                       "namespace is netdevice-snmp:<id>, app names cannot contain a colon",
	"api/network_devices_snmp_sample.go:snmpDeviceConfig":                "namespace is netdevice-snmp:<id>, app names cannot contain a colon",
	"api/settings_mqtt.go:mqttConfig":                                    "namespace is the constant _cp/mqtt, the slash means no app name can take it",
	"api/settings_mqtt.go:mqttStatus":                                    "namespace is the constant _cp/mqtt, the slash means no app name can take it",
	"api/settings_mqtt.go:handleSetMQTTPassword":                         "namespace is the constant _cp/mqtt, the slash means no app name can take it",
}

// builderNameRe matches the namespace builders and namespace constants that always yield a slashed or prefixed control plane key.
var builderNameRe = regexp.MustCompile(`(?i)(secretskey|secretsns|secretservice|secretns|secretref|secretprefix|secretsnamespace|credentialref|secretslot)$|^(keyservice|samlkeyservice|secretsservice|jobsecretsservice|tokenstateservice|oidcsigningkeyservicename|secretsservicename|secretsowner|ownerkey|osenv|servicename|oraclesealednamespace)$`)

func calleeName(e ast.Expr) string {
	switch fn := e.(type) {
	case *ast.SelectorExpr:
		return fn.Sel.Name
	case *ast.Ident:
		return fn.Name
	}
	return ""
}

// assignedExprs maps a local identifier to the single expression it is declared or assigned from.
func assignedExprs(body *ast.BlockStmt) map[string]ast.Expr {
	out := map[string]ast.Expr{}
	multi := map[string]bool{}
	note := func(name string, v ast.Expr) {
		if _, dup := out[name]; dup {
			multi[name] = true
		}
		out[name] = v
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch st := n.(type) {
		case *ast.AssignStmt:
			if len(st.Lhs) == len(st.Rhs) {
				for i, l := range st.Lhs {
					if id, ok := l.(*ast.Ident); ok {
						note(id.Name, st.Rhs[i])
					}
				}
			}
		case *ast.ValueSpec:
			for i, id := range st.Names {
				if i < len(st.Values) {
					note(id.Name, st.Values[i])
				}
			}
		}
		return true
	})
	for k := range multi {
		delete(out, k)
	}
	return out
}

// builderSafe reports whether the namespace expression is built by a control plane namespace builder, directly or through a local variable.
func builderSafe(e ast.Expr, assigns map[string]ast.Expr, depth int) bool {
	if depth > 4 {
		return false
	}
	switch x := e.(type) {
	case *ast.CallExpr:
		return builderNameRe.MatchString(calleeName(x.Fun))
	case *ast.SelectorExpr:
		return builderNameRe.MatchString(x.Sel.Name)
	case *ast.BinaryExpr:
		return x.Op == token.ADD && builderSafe(x.X, assigns, depth+1)
	case *ast.ParenExpr:
		return builderSafe(x.X, assigns, depth+1)
	case *ast.Ident:
		if builderNameRe.MatchString(x.Name) {
			return true
		}
		if v, ok := assigns[x.Name]; ok {
			return builderSafe(v, assigns, depth+1)
		}
	}
	return false
}

type nsSite struct {
	key, pos, method, expr string
}

func enclosingGuarded(body *ast.BlockStmt) map[string]bool {
	g := map[string]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok || len(c.Args) == 0 {
			return true
		}
		name := ""
		switch fn := c.Fun.(type) {
		case *ast.SelectorExpr:
			name = fn.Sel.Name
		case *ast.Ident:
			name = fn.Name
		}
		if guardFuncs[name] {
			for _, a := range c.Args {
				g[types.ExprString(a)] = true
			}
		}
		return true
	})
	return g
}

// classifyManagerCalls fails on any secret Manager call whose namespace is neither a reserved literal, guarded, nor allowlisted.
func classifyManagerCalls(t *testing.T) {
	t.Helper()
	methods := managerNamespaceMethods(t)
	for _, want := range []string{"ListKeys", "DeleteAll", "CopyNamespace", "SealValue", "ExistsForServices", "SetBuildEnabled", "BuildEnabled", "SetValue", "Resolve"} {
		if _, ok := methods[want]; !ok {
			t.Fatalf("derived namespace methods miss %s, the derivation is broken: %v", want, methods)
		}
	}
	fset := token.NewFileSet()
	var bad []nsSite
	used := map[string]bool{}
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "testdata" {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, perr := parser.ParseFile(fset, path, nil, 0)
		if perr != nil {
			return nil
		}
		rel := strings.TrimPrefix(filepath.ToSlash(path), "../")
		for _, decl := range f.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			guarded := enclosingGuarded(fd.Body)
			assigns := assignedExprs(fd.Body)
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				m, ok := methods[sel.Sel.Name]
				if !ok || len(call.Args) != m.arity {
					return true
				}
				for _, p := range m.pos {
					arg := call.Args[p]
					if s, isLit := stringLit(arg); isLit {
						if !ReservedNameCovers(s) {
							bad = append(bad, nsSite{rel + ":" + fd.Name.Name, fset.Position(call.Pos()).String(), sel.Sel.Name, strconvQuote(s)})
						}
						continue
					}
					expr := types.ExprString(arg)
					if guarded[expr] || builderSafe(arg, assigns, 0) {
						continue
					}
					key := rel + ":" + fd.Name.Name
					if _, ok := namespaceAllowlist[key]; ok {
						used[key] = true
						continue
					}
					if _, ok := namespaceAllowlist[rel+":*"]; ok {
						used[rel+":*"] = true
						continue
					}
					bad = append(bad, nsSite{key, fset.Position(call.Pos()).String(), sel.Sel.Name, expr})
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Slice(bad, func(i, j int) bool { return bad[i].pos < bad[j].pos })
	for _, b := range bad {
		t.Errorf("%s: %s namespace %s is not a reserved literal, guarded by secrets.AppNamespace in the same function, or listed in namespaceAllowlist as %q", b.pos, b.method, b.expr, b.key)
	}
	for k, why := range namespaceAllowlist {
		if why == "" {
			t.Errorf("allowlist entry %q has no reason", k)
		}
		if !used[k] {
			t.Errorf("allowlist entry %q matches no call site, remove it", k)
		}
	}
}

func strconvQuote(s string) string { return "\"" + s + "\"" }
