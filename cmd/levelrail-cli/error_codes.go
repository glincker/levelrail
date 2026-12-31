package main

import (
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/brand"
)

// errorCodeInfo is one registry row; error_codes_gen.go lists them.
type errorCodeInfo struct {
	Code, Source, Why, Fix string
}

// errorCodeExplanation is the --json shape of `explain <code>`.
type errorCodeExplanation struct {
	Code  string `json:"code"`
	Title string `json:"title"`
	Why   string `json:"why"`
	Next  string `json:"next"`
	Docs  string `json:"docs"`
}

// apiCodeText covers the codes whose registry holds only the value, so the
// server text lives in the handlers; TestExplain_EveryRegisteredCodeHasText fails on a gap.
var apiCodeText = map[string]struct{ why, fix string }{
	"app_not_found":                        {"No app has that name on this server.", "Run {prog} apps list and use one of the names shown."},
	"database_not_found":                   {"No database has that name on this server.", "Run {prog} databases list and use one of the names shown."},
	"node_not_found":                       {"No node has that id or name.", "Run {prog} nodes list and use one of the ids shown."},
	"app_name_held":                        {"A deleted app still holds this name.", "Restore or permanently remove the deleted app, or choose another name."},
	"app_name_taken":                       {"An app with this name already exists.", "Choose another app name, or work on the existing app."},
	"database_name_taken":                  {"A database with this name already exists.", "Choose another database name, or use the existing one."},
	"deploy_in_progress":                   {"A deploy for this app is already running.", "Wait for it to finish or cancel it, then deploy again."},
	"master_key_missing":                   {"The control plane has no master key, so features that store secrets are off.", "Set the master key on the control plane, restart it, then retry."},
	"git_source_missing":                   {"The app has no git source connected.", "Connect a git source to the app, then retry."},
	"registry_credential_not_found":        {"No registry credential has that name.", "Run {prog} registries list and use one of the names shown."},
	"git_connection_not_found":             {"No single git connection has that name.", "Connect the git account in the git settings, or rename the connection so the name is unique."},
	"git_source_refused":                   {"The declared repository does not fit the live git connection.", "Read the reason on the plan line, then fix source.connection or leave out source to keep the live setup."},
	"backup_not_found":                     {"No backup has that id, it may have been pruned.", "Run {prog} backups list and pick an id that is still listed."},
	"backup_folder_unusable":               {"The server cannot use the local backup folder.", "Check that the folder exists on the server and that the control plane can write to it, then test the target again."},
	"port_invalid":                         {"The port is outside the range 1 to 65535.", "Use a port number from 1 to 65535."},
	"quota_exceeded":                       {"The write would take the bucket over its quota.", "Delete objects or raise the bucket quota, then upload again."},
	"telemetry_not_configured":             {"Telemetry storage is not set up on this control plane.", "Turn telemetry storage on in the control plane settings, then retry."},
	"docker_unavailable":                   {"Docker is not responding on the server, so anything that needs a container cannot start.", "Check the Docker service on the server, then retry. {prog} doctor shows the server side checks."},
	"timeout":                              {"The server gave up waiting on a step before it finished.", "Retry once, and if it repeats check the server load with {prog} doctor."},
	"database_busy":                        {"The control plane database was busy and did not answer in time.", "Wait a few seconds and retry; a long running backup or import can hold it."},
	"registry_unreachable":                 {"The server could not reach the image registry.", "Check the registry address and the server network, then retry."},
	"internal_error":                       {"The server hit an unexpected failure it could not classify.", "Retry, and if it repeats send the request id from the error to the operator."},
	"env_key_invalid":                      {"An environment variable name is not valid, names are letters, digits and underscores.", "Rename the key and run the command again."},
	"invalid_service_name":                 {"A service name is not valid, names are lowercase letters, digits and dashes.", "Pick a valid name and run the command again."},
	"name_unavailable":                     {"The name is already taken by another resource.", "Choose another name, or list what exists with {prog} apps list."},
	"env_dual_home":                        {"A key would be both a plain variable and a secret.", "Keep one of them, then set the key again."},
	"commit_signature_unsigned":            {"This app only deploys signed commits and the commit has no signature.", "Sign the commit with an allowed SSH key and push again, or turn the rule off with {prog} commit-signing set APP."},
	"commit_signature_unknown_key":         {"The commit is signed by a key that is not on the app's allowed list.", "Add the signing key with {prog} commit-signing set APP --require --keys-file FILE, or sign with an allowed key."},
	"commit_signature_invalid":             {"The commit signature does not verify against its content.", "Re-sign the commit and push again."},
	"commit_signature_unsupported":         {"The commit uses a signature format that is not checked, such as GPG.", "Sign commits with an SSH key (git config gpg.format ssh)."},
	"commit_signature_unverifiable":        {"The commit could not be fetched or the policy could not be read, so nothing deployed.", "Check the git source credentials and host, then push again."},
	"bulk_confirm_required":                {"The bulk upgrade needs the confirm token from a dry run that matches the current plan.", "Run {prog} apps template-upgrade bulk without --apply first, then pass its confirm token."},
	"bulk_too_many_apps":                   {"More apps were selected than one bulk upgrade may touch.", "Narrow the request with --app, or raise templates.bulk_upgrade_max_apps."},
	"k8s_app_target_cluster_not_connected": {"The cluster this app targets is not connected or its credential no longer works.", "Run {prog} clusters test NAME, reconnect it if needed, then retry."},
	"k8s_app_target_cluster_unknown":       {"No connected cluster has that name.", "Run {prog} clusters list and use one of the names shown."},
	"k8s_app_target_disabled":              {"Cluster deploy targets for apps are turned off.", "A root user can turn on the setting k8s.app_target_enabled."},
	"k8s_app_target_immutable":             {"An app cannot move to another cluster or namespace after it is created.", "Create a new app that targets the other cluster."},
	"k8s_app_target_root_only":             {"Only a root user can point an app at a cluster.", "Ask a root user, or use a root token."},
	"k8s_app_target_unsupported":           {"This app setting is not supported for apps that deploy to a cluster.", "Remove the unsupported field, such as a secret or vault variable, and retry."},
	"org_accent_invalid":                   {"The organization accent is not one of the presets.", "Use an accent id from GET /api/v1/organizations/presets."},
	"image_unsupported_type":               {"Only PNG and JPEG images are accepted, and the declared content type must match the bytes.", "Convert the image to PNG or JPEG and upload it again."},
	"image_too_large":                      {"The image is larger than the upload limit or too detailed once re-encoded.", "Use a smaller image, or a root user can raise the limit in runtime settings."},
	"image_dimensions_too_large":           {"The image is wider or taller than the allowed number of pixels.", "Resize the image to fit the limit shown in the error, then upload it again."},
	"image_invalid":                        {"The image is empty, damaged or could not be decoded.", "Export the image again from an editor and upload the new file."},
	"overloaded":                           {"The server is running its limit of heavy read requests and the wait queue timed out.", "Wait for the Retry-After seconds and retry, or a root user can raise api.expensive_max_inflight."},
	"image_import_busy":                    {"Two image imports from a URL are already running for this account.", "Wait a few seconds for one to finish, then retry."},
	"image_url_invalid":                    {"The image address is not a plain https URL with the default port and no user name or password.", "Use an https link to the image file, without credentials."},
	"image_url_blocked":                    {"The image address points at a private, loopback or otherwise internal address, which the server refuses to contact.", "Use a link to an image on a public host, or upload the file instead."},
	"image_url_fetch_failed":               {"The server could not download the image: it timed out, answered with an error or redirected too often.", "Check the link opens an image in a browser, then retry, or upload the file instead."},
	"image_url_import_disabled":            {"Importing an image from a URL is turned off on this server.", "Upload the file instead, or a root user can turn on the setting profile.image_url_import_enabled."},
	"org_banner_invalid":                   {"The organization banner is not one of the presets.", "Use a banner id from GET /api/v1/organizations/presets."},
	"k8s_aks_disabled":                     {"Connecting an Azure AKS cluster is turned off.", "A root user can turn on the setting k8s.aks_enabled."},
	"k8s_gke_disabled":                     {"Connecting a Google GKE cluster is turned off.", "A root user can turn on the setting k8s.gke_enabled."},
	"k8s_eks_disabled":                     {"Connecting an Amazon EKS cluster is turned off.", "A root user can turn on the setting k8s.eks_enabled."},
	"k8s_agent_disabled":                   {"Connecting a cluster behind a firewall through an agent is turned off.", "A root user can turn on the setting k8s.cluster_agent_enabled."},
	"k8s_agent_image_unset":                {"No cluster agent image is configured, so no install manifest can be made.", "A root user can set the setting k8s.cluster_agent_image to a digest pinned image reference."},
	"node_cluster_agent":                   {"This node only serves a Kubernetes cluster and takes no workloads.", "Pick another node, or disconnect the cluster to release it."},
	"k8s_agent_offline":                    {"The agent for this cluster is not connected.", "Check that the agent pod is running in the cluster and can reach the control plane address, then try again."},
	"k8s_local_clusters_disabled":          {"Connecting a local or private address cluster is turned off.", "A root user can turn on the setting k8s.local_clusters_enabled."},
	"k8s_revision_gone":                    {"That rollout revision no longer exists in the cluster.", "Run {prog} clusters rollout history NAME APP and pick a revision still listed."},
	"domain_taken":                         {"That domain is already used by another app or team, or was released recently and is held for its previous owner.", "Pick another domain, or ask a root user to review the claim or the hold."},
	"emergency_locked":                     {"An administrator engaged the emergency lock, so deploys are frozen.", "Ask a root user to run {prog} security lock-status and unlock when the incident is over."},
	"token_ip_not_allowed":                 {"This token only works from certain networks and the request came from another address.", "Run the command from an allowed network, or ask the token owner to change its networks."},
}

var codeShapeRe = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)+$`)

func lookupErrorCode(prog, code string) (errorCodeExplanation, bool) {
	for _, c := range registeredErrorCodes {
		if c.Code != code {
			continue
		}
		why, fix := c.Why, c.Fix
		if t, ok := apiCodeText[code]; ok && why == "" {
			why, fix = t.why, t.fix
		}
		exp := errorCodeExplanation{Code: code, Title: strings.ReplaceAll(code, "_", " "), Why: why, Next: strings.ReplaceAll(fix, "{prog}", prog)}
		if exp.Next == "" {
			exp.Next = prog + " doctor"
		}
		if c.Source == "deploy" {
			if b, err := brand.LoadEmbedded(); err == nil && b.DocsURL != "" {
				exp.Docs = strings.TrimRight(b.DocsURL, "/") + "/deploy-failures#" + code
			}
		}
		return exp, true
	}
	return errorCodeExplanation{}, false
}

func knownErrorCodes() []string {
	names := make([]string, 0, len(registeredErrorCodes))
	for _, c := range registeredErrorCodes {
		names = append(names, c.Code)
	}
	sort.Strings(names)
	return names
}

func isKnownErrorCode(code string) bool {
	_, ok := lookupErrorCode(cliProg, code)
	return ok
}

// explainErrorCode handles `explain <code>` and the bare list; handled is false when arg is a resource path.
func explainErrorCode(prog, arg string, asJSON bool, stdout, stderr io.Writer) (code int, handled bool) {
	if arg == "" {
		return listErrorCodes(prog, asJSON, stdout, stderr), true
	}
	if exp, ok := lookupErrorCode(prog, arg); ok {
		if asJSON {
			_ = writeJSONValue(stdout, exp)
			return exitOK, true
		}
		_, _ = fmt.Fprintf(stdout, "CODE:   %s\nWHAT:   %s\nWHY:    %s\nNEXT:   %s\n", exp.Code, exp.Title, exp.Why, exp.Next)
		if exp.Docs != "" {
			_, _ = fmt.Fprintf(stdout, "DOCS:   %s\n", exp.Docs)
		}
		return exitOK, true
	}
	return 0, false
}

// unknownErrorCode is reported only for code-shaped input that no resource path matched.
func unknownErrorCode(prog, arg string, asJSON bool, stdout, stderr io.Writer) (int, bool) {
	if !codeShapeRe.MatchString(arg) {
		return 0, false
	}
	base := newValidationError("unknown error code %s", arg)
	err := withGuidance(base, "no stable error code has this name", prog+" explain")
	if m := closestMatches(knownErrorCodes(), arg); len(m) > 0 {
		err = withGuidance(base, "did you mean "+strings.Join(m, ", ")+"?", prog+" explain "+m[0])
	}
	return reportError(stdout, stderr, asJSON, err), true
}

func listErrorCodes(prog string, asJSON bool, stdout, stderr io.Writer) int {
	rows := make([]map[string]string, 0, len(registeredErrorCodes))
	tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
	for _, name := range knownErrorCodes() {
		exp, _ := lookupErrorCode(prog, name)
		rows = append(rows, map[string]string{"code": name, "title": firstSentence(exp.Why)})
		if !asJSON {
			_, _ = fmt.Fprintf(tw, "%s\t%s\n", name, firstSentence(exp.Why))
		}
	}
	if asJSON {
		if err := writeJSONValue(stdout, rows); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
		return exitOK
	}
	_ = tw.Flush()
	return exitOK
}

func firstSentence(s string) string {
	if i := strings.Index(s, ". "); i > 0 {
		return s[:i+1]
	}
	return s
}

// explainHintLine is the closing line of a failing command's error output, empty for an unknown code.
func explainHintLine(prog, code string) string {
	if code == "" || !isKnownErrorCode(code) {
		return ""
	}
	return "hint:  run " + prog + " explain " + code + " for what it means\n"
}
