package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// envWriteCalls are store writes that can remove or empty an app env key.
var envWriteCalls = map[string]bool{
	"SaveDesiredService": true, "MergeServiceEnv": true, "ReplaceServiceEnv": true, "ApplyEnvPlan": true,
	"SetServiceDatabaseEnvVar": true, "DeleteSecret": true, "DeleteSecretValue": true,
	"SetServiceVaultEnvVar": true, "SetVaultEnv": true,
	// Restoring a snapshot rewrites env from history, an empty value included.
	"RestoreSnapshot": true, "RollbackDesired": true,
}

// isEnvWriteCall also catches the calls that only write when they empty a value: a literal
// empty secret value, or undeclaring a secret env key.
func isEnvWriteCall(name string, args []ast.Expr) bool {
	if envWriteCalls[name] {
		return true
	}
	switch name {
	case "SetValueGuarded", "SetValue":
		if len(args) >= 4 {
			lit, ok := args[3].(*ast.BasicLit)
			return ok && lit.Value == `""`
		}
	case "SetServiceSecretEnvDeclared", "declareSecretEnv":
		if len(args) > 0 {
			id, ok := args[len(args)-1].(*ast.Ident)
			return ok && id.Name == "false"
		}
	}
	return false
}

// isWrappedSaveCall catches insertedSaver(store, suspended, save)(...), where the save is only an argument.
func isWrappedSaveCall(call *ast.CallExpr) bool {
	wrapper, ok := call.Fun.(*ast.CallExpr)
	if !ok || len(wrapper.Args) != 3 {
		return false
	}
	if id, ok := wrapper.Fun.(*ast.Ident); !ok || id.Name != "insertedSaver" {
		return false
	}
	save, ok := wrapper.Args[2].(*ast.SelectorExpr)
	return ok && envWriteCalls[save.Sel.Name]
}

var envContractGuardCalls = map[string]bool{
	"envContractWriteGuardService": true, "envContractDryRunGuard": true, "envContractSkipReason": true, "envContractRefusal": true,
}

// envWriteExempt keys are "file:Receiver.Func" (receiver empty for a plain function), each with the reason.
// Entries marked "reviewed safe" were judged against the contract and need no guard.
var envWriteExempt = map[string]string{ //nolint:gosec // function names and reasons, not credentials
	"shared_env_secrets.go:Router.eraseUnmarkedSharedSecret":        "reviewed safe: only erases the sealed value of a key that is not marked secret, after a failed mark; a marked key is kept",
	"preview_fork_data.go:Router.detachForkPreview":                 "only removes a fork preview's links to databases not created empty for it, refusing would leave untrusted code on production data",
	"trace_switch.go:traceSwitchCall.rollback":                      "reviewed safe: undoes only the switch's own untouched env change after a refused redeploy",
	"apps_clone_data.go:Router.saveClone":                           "reviewed safe: creates a new app only, the insert-only save refuses an existing row, so no contracted env is touched",
	"apps_k8s_target.go:Router.createK8sTargetApp":                  "creates a new cluster app, no contract exists yet; its env goes to the cluster deploy path",
	"app_import_stage.go:importApplier.finishStaging":               "reviewed safe: writes the staged row of an app being imported, which has no contract yet",
	"apps_models.go:Router.deleteAttachedSecret":                    "removes only the key an attachment injected, which the contract does not cover",
	"apps_connections.go:Router.createAppConnection":                "adds or repoints a database link, never removes a key",
	"apps_vault_env.go:Router.handleSetAppVaultEnv":                 "adds a reference, never removes a key; a plain home of the same key stays until it is unset",
	"apps_create.go:Router.saveNewOnly":                             "reviewed safe: creates a new app only, the revision check refuses an existing row, so no contracted env is touched",
	"cloud_do_oauth.go:Router.doOAuthAccessToken":                   "cloud account token slot, not an app env key",
	"cloud_do_oauth.go:Router.revokeDOOAuthAccount":                 "cloud account token slot, not an app env key",
	"database_password_rotation.go:dbRotationSecrets.DeleteValue":   "UNREVIEWED: empties a database rotation secret slot, not an app env key as far as seen",
	"database_ref_dangling.go:Router.detachAppDatabaseRefs":         "UNREVIEWED: removes database refs on a forced delete; the key then counts as missing, as a dead ref did",
	"environment_clone.go:Router.cloneOneAppScoped":                 "creates a new app (clone or sandbox), no contract exists yet",
	"git_webhook_secret_grace.go:Router.clearOldWebhookSecret":      "reviewed safe: empties only the previous webhook secret and its deadline in the git source's own secret namespace, never an app env key",
	"platform_import.go:importApplier.CreateApp":                    "creates a new app, no contract exists yet",
	"recently_deleted.go:Router.restoreDeletedApp":                  "re-creates a deleted app whose contract was removed with it",
	"routes_project_clone_apply.go:Router.saveClonedServiceRow":     "creates a new app, no contract exists yet",
	"shared_env_rotate.go:rotationBackend.sharedDeleteValue":        "reviewed safe: refuses every key but the grace-window previous copy that rotation itself wrote",
	"secret_rotation_policies.go:rotationBackend.DeleteValue":       "reviewed safe: rotation drops a value only after the policy has replaced the key with a new one",
	"canary.go:Router.runCanary":                                    "writes a new clone only, removes no key",
	"database_links.go:Router.replaceDatabaseLink":                  "repoints a key, removes none",
	"database_password_copies.go:Router.linkPasswordCopies":         "repoints a key, removes none",
	"connection_secret.go:Router.deleteConnectionSecret":            "clears a control plane connection secret, not an app env key",
	"database_from_sqlite.go:Router.handleSwitchSqliteMove":         "sqliteSwitchRefusal checks the contract before the copy and again under the lock before the write",
	"database_from_sqlite.go:Router.handleUndoSqliteMove":           "sqliteUndoRefusal runs the freeze, protected environment and env contract checks before the write",
	"stack_database_links.go:Router.relinkCloneDatabases":           "links the cloned stack's own members to their databases, never removes a key; authorizeStackRelink checks first",
	"backup_targets.go:Router.blankBackupTargetKeys":                "empties a backup target's own secret namespace, never an app env key",
	"backup_targets.go:Router.dropConnectionRef":                    "removes a backup target's borrowed connection reference, never an app env key",
	"registry_credentials.go:Router.handleUpdateRegistryCredential": "unlinks a git connection in the registry credential's secret namespace, never an app env key",
}

func TestEveryEnvWritingFunctionIsGuardedOrExempt(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no source files: %v", err)
	}
	fset := token.NewFileSet()
	seen := map[string]bool{}
	var missing []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			// The adapter only forwards a save; the RestoreSnapshot and RollbackDesired callers are what get checked.
			if enumReceiverName(fn) == "deployTriggerImageStore." {
				continue
			}
			writes, guarded := false, false
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				writes = writes || isWrappedSaveCall(call)
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
					writes = writes || isEnvWriteCall(sel.Sel.Name, call.Args)
					guarded = guarded || envContractGuardCalls[sel.Sel.Name]
				}
				return true
			})
			if !writes {
				continue
			}
			key := f + ":" + enumReceiverName(fn) + fn.Name.Name
			seen[key] = true
			if _, exempt := envWriteExempt[key]; !guarded && !exempt {
				missing = append(missing, key)
			}
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("env writing functions neither guarded by the env contract nor exempt with a reason:\n%s", strings.Join(missing, "\n"))
	}
	for name := range envWriteExempt {
		if !seen[name] {
			t.Errorf("exempt entry %s no longer writes env: remove it", name)
		}
	}
}

func enumReceiverName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return ""
	}
	t := fn.Recv.List[0].Type
	if star, ok := t.(*ast.StarExpr); ok {
		t = star.X
	}
	if id, ok := t.(*ast.Ident); ok {
		return id.Name + "."
	}
	return ""
}
