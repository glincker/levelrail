package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const cloudCredentialEnv = "LEVELRAIL_CLOUD_CREDENTIAL" //nolint:gosec // env var name, not a credential

func cloudAccountsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s cloud doctor [--account ID] [--deep] [--json]
  %[1]s cloud accounts list|verify|probe|regions|rm|grants [ID]
  %[1]s cloud accounts add ID --provider P [--method M] [--region R] [--role-arn ARN] [--account-id ID] [--external-id X] [--label L] [--team T]
  %[1]s cloud accounts add ID --provider oracle --tenancy OCID --user OCID --fingerprint FP --compartment OCID --region R [--subnet OCID]
  %[1]s cloud accounts oauth-url digitalocean
  %[1]s cloud accounts add ID --provider oracle --auth oci_session --oci-profile DEFAULT --compartment OCID
  %[1]s cloud accounts relogin ID [--oci-profile DEFAULT]   (run "oci session authenticate" first)
  %[1]s cloud grants list ACCOUNT
  %[1]s cloud grants add ACCOUNT --principal-type user|team --principal-id ID --actions A,B [--resource-kind K --resource-ref R] [--expires-in 720h]
  %[1]s cloud grants update ACCOUNT GRANT [--actions A,B] [--expires-in 720h]
  %[1]s cloud grants rm ACCOUNT GRANT
  %[1]s cloud instances events ACCOUNT INSTANCE
  %[1]s cloud instances list ACCOUNT [--region R]
  %[1]s cloud instances show|start|stop|soft-stop|reboot|soft-reboot|rm ACCOUNT INSTANCE
  %[1]s cloud instances resize ACCOUNT INSTANCE [--type T] [--ocpus N] [--memory-gb N]
  %[1]s cloud instances tag ACCOUNT INSTANCE KEY=VALUE...
  %[1]s cloud spend ACCOUNT [--refresh]
  %[1]s cloud spend ACCOUNT --instance-type T [--region R]   price of one instance type before creating it
  %[1]s cloud aws link-kit --trusted-principal ARN [--role-name N] [--region R] [--template-url URL] [--guard-policy ARN]
  %[1]s cloud aws sso login --start-url URL --sso-region R [--account-id ID --role-name N --name LABEL] | --relogin ACCOUNT
  %[1]s cloud aws vault-kit --account-id ID --vault-principal ARN [--role-name N] [--mount M] [--vault-role R] [--namespace NS] [--region R]
  %[1]s cloud aws ecr|acm|secrets|rds|snapshots|metrics|logs|idle|audit|guard|cleanup-plan ACCOUNT ... (run "cloud aws" for details)
  %[1]s cloud oracle policy-kit --group G --compartment NAME_OR_OCID [--policy-name N] [--manage]

The provider credential for "accounts add" is read from %[2]s, never from a flag (for oracle it is the PEM private key).
"rm" on an instance terminates it and needs the root ability; add --keep-boot-volume to keep the disk.
`, prog, cloudCredentialEnv)
}

type cloudRow = map[string]any

func cellOf(m cloudRow, keys ...string) string {
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		v, ok := m[k]
		if !ok || v == nil {
			out = append(out, "-")
			continue
		}
		out = append(out, fmt.Sprint(v))
	}
	return strings.Join(out, "\t")
}

func printCloudTable(out io.Writer, head []string, rows []cloudRow, keys ...string) {
	tw := tabwriter.NewWriter(termWriter(out), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, strings.Join(head, "\t"))
	for _, r := range rows {
		_, _ = fmt.Fprintln(tw, cellOf(r, keys...))
	}
	_ = tw.Flush()
}

// cloudCall parses the shared API flags plus the command's own, then hands the client and positional args to fn.
func cloudCall(prog, label string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), setup func(*flag.FlagSet), fn func(c *apiclient.Client, pos []string, of outputFlags) (any, func(), error)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, cloudJSONUsage, stderr)
	if setup != nil {
		setup(fs)
	}
	var pos []string
	for len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		pos, args = append(pos, args[0]), args[1:]
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	pos = append(pos, fs.Args()...)
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	data, table, err := fn(client, pos, of)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	if table == nil {
		return exitOK
	}
	return renderOrFail(stdout, stderr, of, data, table)
}

func needArgs(stderr io.Writer, prog string, pos []string) bool {
	if len(pos) < 1 {
		_, _ = fmt.Fprintf(stderr, "%s: an account ID is required\n", prog)
		return false
	}
	return true
}

func runCloudAccounts(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, cloudAccountsUsage(prog))
		return exitUsage
	}
	verb, rest := args[0], args[1:]
	if verb == "help" || verb == "-h" || verb == "--help" {
		_, _ = fmt.Fprint(stdout, cloudAccountsUsage(prog))
		return exitOK
	}
	ctx := context.Background()
	idPath := func(pos []string) string { return "/" + url.PathEscape(pos[0]) }
	switch verb {
	case "list":
		return cloudCall(prog, "cloud accounts list", rest, stdout, stderr, lookupEnv, nil, func(c *apiclient.Client, _ []string, _ outputFlags) (any, func(), error) {
			var rows []cloudRow
			err := c.CloudRequest(ctx, "GET", "", nil, &rows)
			return rows, func() {
				printCloudTable(stdout, []string{"ID", "PROVIDER", "METHOD", "STATUS", "LINKED"}, rows, "id", "provider", "method", "status", "linked")
			}, err
		})
	case "add":
		var provider, method, region, roleARN, accountID, externalID, label, team string
		var tenancy, user, fingerprint, compartment, subnet, profile string
		setup := func(fs *flag.FlagSet) {
			fs.StringVar(&method, "auth", "", "credential method (alias of --method), oci_session for a browser login")
			fs.StringVar(&profile, "oci-profile", "DEFAULT", "oci_session: profile in ~/.oci/config")
			fs.StringVar(&tenancy, "tenancy", "", "oracle tenancy OCID")
			fs.StringVar(&user, "user", "", "oracle user OCID")
			fs.StringVar(&fingerprint, "fingerprint", "", "oracle API key fingerprint")
			fs.StringVar(&compartment, "compartment", "", "oracle compartment OCID")
			fs.StringVar(&subnet, "subnet", "", "oracle subnet OCID, only needed to provision")
			fs.StringVar(&provider, "provider", "", "provider name")
			fs.StringVar(&method, "method", "", "credential method")
			fs.StringVar(&region, "region", "", "region")
			fs.StringVar(&roleARN, "role-arn", "", "AWS role ARN")
			fs.StringVar(&accountID, "account-id", "", "AWS account id")
			fs.StringVar(&externalID, "external-id", "", "external id from the link kit")
			fs.StringVar(&label, "label", "", "display label")
			fs.StringVar(&team, "team", "", "owning team id")
		}
		return cloudCall(prog, "cloud accounts add", rest, stdout, stderr, lookupEnv, setup, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
			if !needArgs(stderr, prog, pos) || provider == "" {
				return nil, nil, fmt.Errorf("an account ID and --provider are required")
			}
			cred, _ := lookupEnv(cloudCredentialEnv)
			body := cloudRow{"id": pos[0], "provider": provider, "method": method, "region": region, "role_arn": roleARN, "account_id": accountID,
				"external_id": externalID, "label": label, "team_id": team, "token": cred, "verify": true}
			if provider == "oracle" && method == "oci_session" {
				home, _ := os.UserHomeDir()
				f, err := readOCIProfile(home, profile)
				if err != nil {
					return nil, nil, err
				}
				body["profile_config"], body["session_token"], body["private_key_pem"] = f.profileText, f.token, f.keyPEM
				body["compartment_ocid"] = compartment
				delete(body, "token")
			} else if provider == "oracle" {
				body["tenancy_ocid"], body["user_ocid"], body["fingerprint"] = tenancy, user, fingerprint
				body["compartment_ocid"], body["subnet_ocid"], body["private_key_pem"] = compartment, subnet, cred
				delete(body, "token")
			}
			var out cloudRow
			err := c.CloudRequest(ctx, "POST", "", body, &out)
			return out, func() {
				printCloudTable(stdout, []string{"ID", "PROVIDER", "STATUS"}, []cloudRow{out}, "id", "provider", "status")
			}, err
		})
	case "relogin":
		var profile string
		setup := func(fs *flag.FlagSet) { fs.StringVar(&profile, "oci-profile", "DEFAULT", "profile in ~/.oci/config") }
		return cloudCall(prog, "cloud accounts relogin", rest, stdout, stderr, lookupEnv, setup, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
			if !needArgs(stderr, prog, pos) {
				return nil, nil, fmt.Errorf("an account ID is required")
			}
			home, _ := os.UserHomeDir()
			f, err := readOCIProfile(home, profile)
			if err != nil {
				return nil, nil, fmt.Errorf("%w (%s)", err, reloginHint(profile))
			}
			var out cloudRow
			err = c.CloudRequest(ctx, "PATCH", idPath(pos), cloudRow{"session_token": f.token, "private_key_pem": f.keyPEM}, &out)
			return out, func() {
				printCloudTable(stdout, []string{"ID", "PROVIDER", "STATUS", "SESSION EXPIRES"}, []cloudRow{out}, "id", "provider", "status", "session_expires_at")
			}, err
		})
	case "verify", "probe":
		return cloudCall(prog, "cloud accounts "+verb, rest, stdout, stderr, lookupEnv, nil, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
			if !needArgs(stderr, prog, pos) {
				return nil, nil, fmt.Errorf("an account ID is required")
			}
			var out cloudRow
			err := c.CloudRequest(ctx, "POST", idPath(pos)+"/"+verb, cloudRow{}, &out)
			return out, func() {
				// probe answers with a capabilities list, verify with ok/class/message.
				if caps, ok := out["capabilities"].([]any); ok {
					rows := make([]cloudRow, 0, len(caps))
					for _, c := range caps {
						if m, ok := c.(map[string]any); ok {
							rows = append(rows, cloudRow(m))
						}
					}
					printCloudTable(stdout, []string{"CAPABILITY", "OK", "VERIFIED", "METHOD"}, rows, "name", "ok", "verified", "method")
					return
				}
				printCloudTable(stdout, []string{"OK", "CLASS", "MESSAGE"}, []cloudRow{out}, "ok", "class", "message")
			}, err
		})
	case "regions", "grants":
		return cloudCall(prog, "cloud accounts "+verb, rest, stdout, stderr, lookupEnv, nil, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
			if !needArgs(stderr, prog, pos) {
				return nil, nil, fmt.Errorf("an account ID is required")
			}
			var rows []cloudRow
			err := c.CloudRequest(ctx, "GET", idPath(pos)+"/"+verb, nil, &rows)
			head, keys := []string{"ID", "NAME"}, []string{"id", "name"}
			if verb == "grants" {
				head, keys = []string{"ID", "PRINCIPAL", "SCOPE", "ACTIONS"}, []string{"id", "principal_id", "resource_kind", "actions"}
			}
			return rows, func() { printCloudTable(stdout, head, rows, keys...) }, err
		})
	case "oauth-url":
		return cloudCall(prog, "cloud accounts oauth-url", rest, stdout, stderr, lookupEnv, nil, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
			if len(pos) != 1 || pos[0] != "digitalocean" {
				return nil, nil, fmt.Errorf("the provider must be digitalocean")
			}
			var out cloudRow
			err := c.CloudRequest(ctx, "GET", "/oauth/digitalocean/start", nil, &out)
			return out, func() { _, _ = fmt.Fprintln(stdout, out["url"]) }, err
		})
	case "rm":
		return cloudCall(prog, "cloud accounts rm", rest, stdout, stderr, lookupEnv, nil, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
			if !needArgs(stderr, prog, pos) {
				return nil, nil, fmt.Errorf("an account ID is required")
			}
			if err := c.CloudRequest(ctx, "DELETE", idPath(pos), nil, nil); err != nil {
				return nil, nil, err
			}
			_, _ = fmt.Fprintf(stdout, "%s: removed\n", pos[0])
			return nil, nil, nil
		})
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown cloud accounts subcommand %q\n\n%s", prog, verb, cloudAccountsUsage(prog))
	return exitUsage
}

var cloudPowerVerbs = map[string]string{"start": "start", "stop": "stop", "soft-stop": "soft_stop", "reboot": "reboot", "soft-reboot": "soft_reboot"}

func runCloudInstances(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, cloudAccountsUsage(prog))
		return exitUsage
	}
	verb, rest := args[0], args[1:]
	ctx := context.Background()
	need := 2
	if verb == "list" {
		need = 1
	}
	var region, itype string
	var ocpus, mem float64
	var keep bool
	setup := func(fs *flag.FlagSet) {
		fs.StringVar(&region, "region", "", "region to list")
		fs.StringVar(&itype, "type", "", "new instance type")
		fs.Float64Var(&ocpus, "ocpus", 0, "new OCPU count")
		fs.Float64Var(&mem, "memory-gb", 0, "new memory in GB")
		fs.BoolVar(&keep, "keep-boot-volume", false, "keep the boot volume when terminating")
	}
	return cloudCall(prog, "cloud instances "+verb, rest, stdout, stderr, lookupEnv, setup, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
		if len(pos) < need {
			return nil, nil, fmt.Errorf("an account ID and instance ID are required")
		}
		base := "/" + url.PathEscape(pos[0]) + "/instances"
		inst := base + "/" + url.PathEscape(strings.Join(pos[1:min(len(pos), 2)], ""))
		switch {
		case verb == "list":
			path := base
			if region != "" {
				path += "?region=" + url.QueryEscape(region)
			}
			var rows []cloudRow
			err := c.CloudRequest(ctx, "GET", path, nil, &rows)
			return rows, func() {
				printCloudTable(stdout, []string{"ID", "NAME", "REGION", "STATE", "SHAPE", "IP", "MANAGED"}, rows, "id", "name", "region", "state", "shape", "public_ipv4", "managed")
			}, err
		case verb == "events":
			var out cloudInstanceEvents
			err := c.CloudRequest(ctx, "GET", "/"+url.PathEscape(pos[0])+"/instances/"+url.PathEscape(pos[1])+"/events", nil, &out)
			return out, func() {
				if out.State != "ok" {
					_, _ = fmt.Fprintln(stdout, "this provider does not report instance events")
					return
				}
				if len(out.Events) == 0 {
					_, _ = fmt.Fprintf(stdout, "no events since %s\n", out.Since)
					return
				}
				printCloudTable(stdout, []string{"TIME", "KIND", "STATUS", "MESSAGE"}, out.Events, "time", "kind", "status", "message")
			}, err
		case verb == "show":
			var out cloudRow
			err := c.CloudRequest(ctx, "GET", inst, nil, &out)
			return out, func() {
				printCloudTable(stdout, []string{"ID", "NAME", "REGION", "STATE", "SHAPE"}, []cloudRow{out}, "id", "name", "region", "state", "shape")
			}, err
		case cloudPowerVerbs[verb] != "":
			err := c.CloudRequest(ctx, "POST", inst+"/actions", cloudRow{"action": cloudPowerVerbs[verb]}, nil)
			return nil, func() {
				_, _ = fmt.Fprintf(stdout, "%s: %s accepted; check it with: %s cloud instances show %s %s\n", pos[1], verb, prog, pos[0], pos[1])
			}, err
		case verb == "resize":
			err := c.CloudRequest(ctx, "POST", inst+"/resize", cloudRow{"instance_type": itype, "ocpus": ocpus, "memory_gb": mem}, nil)
			return nil, func() {
				_, _ = fmt.Fprintf(stdout, "%s: resize accepted; check it with: %s cloud instances show %s %s\n", pos[1], prog, pos[0], pos[1])
			}, err
		case verb == "tag":
			tags := cloudRow{}
			for _, kv := range pos[2:] {
				k, v, ok := strings.Cut(kv, "=")
				if !ok {
					return nil, nil, fmt.Errorf("tags are KEY=VALUE, got %q", kv)
				}
				tags[k] = v
			}
			err := c.CloudRequest(ctx, "PUT", inst+"/tags", cloudRow{"tags": tags}, nil)
			return nil, func() { _, _ = fmt.Fprintf(stdout, "%s: tags updated\n", pos[1]) }, err
		case verb == "rm":
			path := inst
			if keep {
				path += "?keep_boot_volume=true"
			}
			err := c.CloudRequest(ctx, "DELETE", path, nil, nil)
			return nil, func() {
				_, _ = fmt.Fprintf(stdout, "%s: terminate accepted; check it with: %s cloud instances show %s %s\n", pos[1], prog, pos[0], pos[1])
			}, err
		}
		return nil, nil, fmt.Errorf("unknown instances subcommand %q", verb)
	})
}

type cloudInstanceEvents struct {
	State  string     `json:"state"`
	Since  string     `json:"since"`
	Events []cloudRow `json:"events"`
}

func runCloudSpend(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var refresh bool
	var itype, region string
	setup := func(fs *flag.FlagSet) {
		fs.StringVar(&itype, "instance-type", "", "estimate the price of this instance type instead of showing spend")
		fs.StringVar(&region, "region", "", "region for --instance-type")
		fs.BoolVar(&refresh, "refresh", false, "force a provider refresh (rate limited)")
	}
	return cloudCall(prog, "cloud spend", args, stdout, stderr, lookupEnv, setup, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
		if len(pos) < 1 {
			return nil, nil, fmt.Errorf("an account ID is required")
		}
		var out cloudRow
		if itype != "" {
			q := url.Values{"instance_type": {itype}, "region": {region}}
			err := c.CloudRequest(context.Background(), "GET", "/"+url.PathEscape(pos[0])+"/spend/estimate?"+q.Encode(), nil, &out)
			return out, func() {
				printCloudTable(stdout, []string{"HOURLY", "MONTHLY", "CURRENCY", "ESTIMATED"}, []cloudRow{out}, "hourly", "monthly", "currency", "estimated")
			}, err
		}
		method, path := "GET", "/"+url.PathEscape(pos[0])+"/spend"
		if refresh {
			method, path = "POST", path+"/refresh"
		}
		err := c.CloudRequest(context.Background(), method, path, nil, &out)
		return out, func() {
			printCloudTable(stdout, []string{"STATE", "SOURCE", "ESTIMATED", "STALE", "TOTALS"}, []cloudRow{out}, "state", "source", "estimated", "stale", "totals")
			printSpendDetail(stdout, out)
			_, _ = fmt.Fprintf(stdout, "\nLast read from the provider: %s (data as of %s)\n", spendTime(out, "fetched_at"), spendTime(out, "data_as_of"))
		}, err
	})
}

// spendTopServices caps the by_service rows in the table; --json still has them all.
const spendTopServices = 5

func spendAmount(m map[string]any, key string) string {
	f, ok := m[key].(float64)
	if !ok {
		return "-"
	}
	return strconv.FormatFloat(f, 'f', 2, 64)
}

func spendText(m map[string]any, key string) string {
	if s, ok := m[key].(string); ok && s != "" {
		return s
	}
	return "-"
}

// spendTime shows a report timestamp in local time; a zero or missing one is unknown.
func spendTime(m map[string]any, key string) string {
	t, err := time.Parse(time.RFC3339, spendText(m, key))
	if err != nil || t.IsZero() {
		return "unknown"
	}
	return t.Local().Format(time.DateTime)
}

// printSpendDetail prints the forecast, top services and budgets under the summary row.
func printSpendDetail(out io.Writer, rep cloudRow) {
	if f, ok := rep["forecast"].(map[string]any); ok {
		_, _ = fmt.Fprintf(out, "\nFORECAST  %s %s (%s)\n", spendAmount(f, "amount"), spendText(f, "currency"), spendText(f, "source"))
	}
	if rows, ok := rep["by_service"].([]any); ok && len(rows) > 0 {
		lines := make([]map[string]any, 0, len(rows))
		for _, r := range rows {
			if m, ok := r.(map[string]any); ok {
				lines = append(lines, m)
			}
		}
		sort.SliceStable(lines, func(i, j int) bool {
			a, _ := lines[i]["amount"].(float64)
			b, _ := lines[j]["amount"].(float64)
			return a > b
		})
		if len(lines) > spendTopServices {
			lines = lines[:spendTopServices]
		}
		_, _ = fmt.Fprintln(out)
		tw := tabwriter.NewWriter(termWriter(out), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "SERVICE\tAMOUNT\tCURRENCY")
		for _, m := range lines {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", spendText(m, "name"), spendAmount(m, "amount"), spendText(m, "currency"))
		}
		_ = tw.Flush()
	}
	if rows, ok := rep["budgets"].([]any); ok && len(rows) > 0 {
		_, _ = fmt.Fprintln(out)
		tw := tabwriter.NewWriter(termWriter(out), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "BUDGET\tAMOUNT\tACTUAL\tFORECAST\tCURRENCY")
		for _, r := range rows {
			if m, ok := r.(map[string]any); ok {
				_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", spendText(m, "name"), spendAmount(m, "amount"),
					spendAmount(m, "actual_spend"), spendAmount(m, "forecasted_spend"), spendText(m, "currency"))
			}
		}
		_ = tw.Flush()
	}
}

func runCloudAWS(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
		_, _ = fmt.Fprint(stdout, cloudAccountsUsage(prog), cloudAWSServicesUsage(prog))
		return exitOK
	}
	if len(args) > 0 && strings.HasPrefix(args[0], "-") {
		// Bare flags belong to link-kit, the original "cloud aws" command.
		args = append([]string{"link-kit"}, args...)
	}
	if len(args) > 0 && isCloudAWSService(args[0]) {
		return runCloudAWSServices(prog, args[0], args[1:], stdout, stderr, lookupEnv)
	}
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, cloudAccountsUsage(prog))
		_, _ = fmt.Fprint(stderr, cloudAWSServicesUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "link-kit":
	case "vault-kit":
		return runCloudAWSVaultKit(prog, args[1:], stdout, stderr, lookupEnv)
	case "sso":
		return runCloudAWSSSO(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprint(stderr, cloudAccountsUsage(prog))
		_, _ = fmt.Fprint(stderr, cloudAWSServicesUsage(prog))
		return exitUsage
	}
	var principal, role, region, tmpl, guard string
	setup := func(fs *flag.FlagSet) {
		fs.StringVar(&principal, "trusted-principal", "", "ARN allowed to assume the role")
		fs.StringVar(&role, "role-name", "", "IAM role name")
		fs.StringVar(&region, "region", "", "region for the quick-create link")
		fs.StringVar(&tmpl, "template-url", "", "https URL where you host the template")
		fs.StringVar(&guard, "guard-policy", "", "managed deny policy ARN to attach")
	}
	return cloudCall(prog, "cloud aws link-kit", args[1:], stdout, stderr, lookupEnv, setup, func(c *apiclient.Client, _ []string, _ outputFlags) (any, func(), error) {
		if principal == "" {
			return nil, nil, fmt.Errorf("--trusted-principal is required")
		}
		var out cloudRow
		err := c.CloudRequest(context.Background(), "POST", "/aws/link-kit", cloudRow{"trusted_principal_arn": principal, "role_name": role,
			"region": region, "template_url": tmpl, "guard_policy_arn": guard}, &out)
		return out, func() {
			for _, k := range []string{"external_id", "quick_create_url", "terraform", "policy_json"} {
				if v, ok := out[k]; ok && v != "" {
					_, _ = fmt.Fprintf(stdout, "# %s\n%v\n\n", k, v)
				}
			}
		}, err
	})
}

func runCloudOracle(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, cloudAccountsUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "policy-kit":
		return runCloudOraclePolicyKit(prog, args[1:], stdout, stderr, lookupEnv)
	}
	_, _ = fmt.Fprint(stderr, cloudAccountsUsage(prog))
	return exitUsage
}

func runCloudOraclePolicyKit(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var group, compartment, name string
	var manage bool
	setup := func(fs *flag.FlagSet) {
		fs.StringVar(&group, "group", "", "OCI group that will hold the user")
		fs.StringVar(&compartment, "compartment", "", "compartment name or OCID")
		fs.StringVar(&name, "policy-name", "", "policy name")
		fs.BoolVar(&manage, "manage", false, "also allow start, stop and provisioning")
	}
	return cloudCall(prog, "cloud oracle policy-kit", args, stdout, stderr, lookupEnv, setup, func(c *apiclient.Client, _ []string, _ outputFlags) (any, func(), error) {
		if group == "" || compartment == "" {
			return nil, nil, fmt.Errorf("--group and --compartment are required")
		}
		var out cloudRow
		err := c.CloudRequest(context.Background(), "POST", "/oracle/policy-kit", cloudRow{"group_name": group, "compartment": compartment, "policy_name": name, "manage": manage}, &out)
		return out, func() {
			for _, k := range []string{"policy_text", "oci_cli"} {
				if v, ok := out[k]; ok && v != "" {
					_, _ = fmt.Fprintf(stdout, "# %s\n%v\n\n", k, v)
				}
			}
		}, err
	})
}

func runCloudGrants(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, cloudAccountsUsage(prog))
		return exitUsage
	}
	verb, rest := args[0], args[1:]
	need := 2
	switch verb {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, cloudAccountsUsage(prog))
		return exitOK
	case "list", "add":
		need = 1
	case "update", "rm":
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown cloud grants subcommand %q\n\n%s", prog, verb, cloudAccountsUsage(prog))
		return exitUsage
	}
	var principalType, principalID, actions, kind, ref, expiresIn string
	setup := func(fs *flag.FlagSet) {
		fs.StringVar(&actions, "actions", "", "comma separated actions the grant allows")
		fs.StringVar(&expiresIn, "expires-in", "", "how long the grant lasts, for example 720h")
		if verb == "add" {
			fs.StringVar(&principalType, "principal-type", "user", "user or team")
			fs.StringVar(&principalID, "principal-id", "", "user or team id")
			fs.StringVar(&kind, "resource-kind", "", "account (default), compartment or instance")
			fs.StringVar(&ref, "resource-ref", "", "compartment or instance id the grant is limited to")
		}
	}
	ctx := context.Background()
	return cloudCall(prog, "cloud grants "+verb, rest, stdout, stderr, lookupEnv, setup, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
		if len(pos) != need {
			return nil, nil, fmt.Errorf("expected an account ID%s", map[int]string{2: " and a grant ID"}[need])
		}
		base := "/" + url.PathEscape(pos[0]) + "/grants"
		body := cloudRow{}
		if actions != "" {
			body["actions"] = strings.Split(actions, ",")
		}
		if expiresIn != "" {
			d, err := time.ParseDuration(expiresIn)
			if err != nil || d <= 0 {
				return nil, nil, newValidationError("--expires-in must be a positive duration such as 720h")
			}
			body["expires_at"] = time.Now().UTC().Add(d).Format(time.RFC3339)
		}
		head := []string{"ID", "TYPE", "PRINCIPAL", "SCOPE", "REF", "ACTIONS", "EXPIRES"}
		keys := []string{"id", "principal_type", "principal_id", "resource_kind", "resource_ref", "actions", "expires_at"}
		var out cloudRow
		var err error
		switch verb {
		case "list":
			var rows []cloudRow
			err = c.CloudRequest(ctx, "GET", base, nil, &rows)
			return rows, func() { printCloudTable(stdout, head, rows, keys...) }, err
		case "add":
			if principalID == "" || actions == "" {
				return nil, nil, newValidationError("--principal-id and --actions are required")
			}
			body["principal_type"], body["principal_id"] = principalType, principalID
			body["resource_kind"], body["resource_ref"] = kind, ref
			err = c.CloudRequest(ctx, "POST", base, body, &out)
		case "update":
			if len(body) == 0 {
				return nil, nil, newValidationError("give --actions or --expires-in")
			}
			err = c.CloudRequest(ctx, "PATCH", base+"/"+url.PathEscape(pos[1]), body, &out)
		case "rm":
			err = c.CloudRequest(ctx, "DELETE", base+"/"+url.PathEscape(pos[1]), nil, nil)
			return map[string]string{"removed": pos[1]}, func() { _, _ = fmt.Fprintf(stdout, "%s: removed\n", pos[1]) }, err
		}
		return out, func() { printCloudTable(stdout, head, []cloudRow{out}, keys...) }, err
	})
}
