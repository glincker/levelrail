package main

import (
	"fmt"
	"io"
)

// Covers oauth, email, and ingress, which a headless first-run setup otherwise cannot reach.
func runSettings(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, settingsUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, settingsUsage(prog))
		return exitOK
	case "heartbeat":
		return runSettingsHeartbeat(prog, args[1:], stdout, stderr, lookupEnv)
	case "ddns":
		return runSettingsDDNS(prog, args[1:], stdout, stderr, lookupEnv)
	case "runtime":
		return runSettingsRuntime(prog, args[1:], stdout, stderr, lookupEnv)
	case "oauth":
		return runSettingsOAuth(prog, args[1:], stdout, stderr, lookupEnv)
	case "email":
		return runSettingsEmail(prog, args[1:], stdout, stderr, lookupEnv)
	case "ingress":
		return runSettingsIngress(prog, args[1:], stdout, stderr, lookupEnv)
	case "edge":
		return runSettingsEdge(prog, args[1:], stdout, stderr, lookupEnv)
	case "dashboard-url":
		return runSettingsDashboardURL(prog, args[1:], stdout, stderr, lookupEnv)
	case "ai-assistant":
		return runSettingsAIAssistant(prog, args[1:], stdout, stderr, lookupEnv)
	case "supply-chain":
		return runSettingsSupplyChain(prog, args[1:], stdout, stderr, lookupEnv)
	case "updates":
		return runSettingsUpdates(prog, args[1:], stdout, stderr, lookupEnv)
	case "ssh-keys":
		return runSettingsSSHKeys(prog, args[1:], stdout, stderr, lookupEnv)
	case "brand":
		return runSettingsBrand(prog, args[1:], stdout, stderr, lookupEnv)
	case "deploy-url-copies":
		return runSettingsDeployURLCopies(prog, args[1:], stdout, stderr, lookupEnv)
	case "deploy-freeze":
		return runSettingsDeployFreeze(prog, args[1:], stdout, stderr, lookupEnv)
	case "vacation":
		return runSettingsVacation(prog, args[1:], stdout, stderr, lookupEnv)
	case "domain-automation":
		return runSettingsDomainAutomation(prog, args[1:], stdout, stderr, lookupEnv)
	case "telemetry":
		return runSettingsTelemetry(prog, args[1:], stdout, stderr, lookupEnv)
	case "beta-features":
		return runSettingsBetaFeatures(prog, args[1:], stdout, stderr, lookupEnv)
	case "profile":
		return runSettingsProfile(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown settings subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, settingsUsage(prog))
		return exitUsage
	}
}

func settingsUsage(prog string) string {
	return filterExperimentalUsage(fmt.Sprintf(`Usage:
  %[1]s settings oauth list [flags]                     show every OAuth sign-in provider's current settings
  %[1]s settings oauth set <provider> [flags]           enable/configure/disable one OAuth sign-in provider
  %[1]s settings email get [flags]                        show the current outbound email (SMTP/SES) settings
  %[1]s settings email set [flags]                        configure outbound email
  %[1]s settings ingress get [flags]                      show the current ingress/ACME settings
  %[1]s settings ingress set [flags]                      configure the primary domain and ACME (Let's Encrypt) settings
  %[1]s settings edge get|set|fix [flags]                 request limits and trusted proxies (fix detects the proxy in front)
  %[1]s settings email branding get|set|preview [flags]  logo, accent color and footer for every rich email
  %[1]s settings heartbeat show|set|clear [flags]         the outbound heartbeat ping
  %[1]s settings ddns show|set|enable|disable|status [flags]   dynamic DNS updates for this server
  %[1]s settings runtime list|get|set|reset|apply [flags]  live runtime settings (stored value wins, env only seeds the default)
  %[1]s settings dashboard-url get [flags]                show the public URL operators use to reach the dashboard
  %[1]s settings dashboard-url set --url URL [flags]      set it (https refuses plain-HTTP sign-in afterwards)
  %[1]s settings ai-assistant get [flags]                 show the current BYOK AI assistant settings
  %[1]s settings ai-assistant providers list|set|test|remove|models [flags]   manage provider keys
  %[1]s settings ai-assistant use <provider> <model> [flags]   pick the model the assistant uses
  %[1]s settings ai-assistant fallback set [provider:model ...] [flags]   models tried when the first fails
  %[1]s settings updates get [flags]                      show the current release channel and auto-update-check setting
  %[1]s settings updates set --channel CHANNEL [--auto-update] [flags]   configure the release channel and auto-update checking
  %[1]s settings supply-chain get|set [flags]             instance-wide image scanning policy apps inherit
  %[1]s settings domain-automation get|set [flags]      the add-a-domain-and-go-live policy
  %[1]s settings beta-features list|set <feature> on|off   gated features, switch one (saved at once)
  %[1]s settings telemetry storage [--preview|--reclaim]  telemetry usage against its total disk budget
  %[1]s settings profile get|set minimal|standard|suite   the server profile: which optional subsystems start
  %[1]s settings ssh-keys list|add|rm   account SSH public keys
  %[1]s settings brand get|set [--name N] [--color HEX] ...   dashboard name, colors, logo and links
  %[1]s settings deploy-url-copies get|set <off|private|public|default>   retained deploy copies: kept, private or public
  %[1]s settings deploy-freeze show [flags]             show the fleet-wide deploy freeze windows
  %[1]s settings deploy-freeze set --cron EXPR --duration D [flags]   replace them with one window
  %[1]s settings deploy-freeze clear [flags]              clear the fleet-wide freeze windows
  %[1]s settings vacation show|on|off [flags]            pause auto deploys and scheduled jobs for N days (on --days N)

Instance-wide configuration, gated at AbilityRoot server-side on every
write. <provider> for "settings oauth set" is one of "google", "github",
or "oidc".

Run "%[1]s settings <resource> <subcommand> -h" for a subcommand's own flags.
`, prog))
}
