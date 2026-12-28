package mcptools

import (
	"context"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Class is a tool's blast radius, the single source for its MCP
// annotations, the server modes, and the assistant's confirmation gate.
type Class int

const (
	// ClassUnset is the zero value of an unclassified tool.
	ClassUnset Class = iota
	// ClassRead tools change nothing.
	ClassRead
	// ClassMutate tools change state but can be undone or re-run.
	ClassMutate
	// ClassDestructive tools delete, roll back or tear down state.
	ClassDestructive
)

func (c Class) String() string {
	switch c {
	case ClassRead:
		return "read"
	case ClassMutate:
		return "mutate"
	case ClassDestructive:
		return "destructive"
	default:
		return "unclassified"
	}
}

type flag uint8

const (
	// flagSensitive marks a tool that touches credentials, secrets or
	// command output.
	flagSensitive flag = 1 << iota
	// flagOutbound marks a tool that reaches outside the control plane
	// (the MCP open-world hint).
	flagOutbound
	// flagUntrusted marks a tool whose result carries workload or
	// third-party authored text.
	flagUntrusted
	// flagWriteGate marks a write tool that exists only when the server
	// runs with Options.AllowWrite.
	flagWriteGate
)

// Meta is one tool's classification.
type Meta struct {
	Class Class
	Group string
	flags flag
}

// Sensitive reports whether the tool touches credentials, secrets or command output.
func (m Meta) Sensitive() bool { return m.flags&flagSensitive != 0 }

// Outbound reports whether the tool reaches outside the control plane.
func (m Meta) Outbound() bool { return m.flags&flagOutbound != 0 }

// Untrusted reports whether the tool's result carries attacker-influenced text.
func (m Meta) Untrusted() bool { return m.flags&flagUntrusted != 0 }

// WriteGated reports whether the tool is hidden unless the server runs with AllowWrite.
func (m Meta) WriteGated() bool { return m.flags&flagWriteGate != 0 }

const (
	clsR = ClassRead
	clsM = ClassMutate
	clsD = ClassDestructive

	sens = flagSensitive
	outb = flagOutbound
	unt  = flagUntrusted
	wg   = flagWriteGate

	// MetaSensitiveKey is the tool _meta key set on sensitive tools.
	MetaSensitiveKey = "levelrail/sensitive"
	// MetaUntrustedKey is the tool _meta key set on tools whose result carries untrusted text.
	MetaUntrustedKey = "levelrail/untrusted-output"
)

// toolTable classifies every registered tool. TestEveryToolClassified
// fails when a registered tool is missing here or an entry has no tool.
var toolTable = map[string]Meta{
	"investigate_app":                       {clsR, "diagnostics", unt},
	"failure_context":                       {clsR, "diagnostics", unt},
	"domain_doctor":                         {clsR, "domains", unt},
	"domain_https_check":                    {clsR, "domains", unt},
	"domain_firewall_plan":                  {clsR, "domains", unt},
	"get_homelab_status":                    {clsR, "system", unt},
	"reverse_dns_check":                     {clsR, "system", 0},
	"proxmox_backups":                       {clsR, "backups", unt},
	"traffic_summary":                       {clsR, "domains", 0},
	"backups_health":                        {clsR, "backups", 0},
	"list_backup_drills":                    {clsR, "backups", unt},
	"get_restore_proof":                     {clsR, "backups", 0},
	"get_upgrade_readiness":                 {clsR, "system", unt},
	"get_template_upgrade_plan":             {clsR, "apps", 0},
	"get_node_hardware":                     {clsR, "nodes", unt},
	"start_disk_self_test":                  {clsM, "nodes", 0},
	"list_server_disks":                     {clsR, "nodes", unt},
	"plan_new_disk":                         {clsR, "nodes", unt},
	"format_new_disk":                       {clsD, "nodes", 0},
	"get_patch_safety":                      {clsR, "nodes", 0},
	"set_patch_safety":                      {clsM, "nodes", 0},
	"get_runtime_update":                    {clsR, "nodes", unt},
	"start_runtime_update":                  {clsD, "nodes", 0},
	"preview_server_settings_copy":          {clsR, "nodes", unt},
	"apply_server_settings_copy":            {clsD, "nodes", 0},
	"list_storage_pools":                    {clsR, "nodes", unt},
	"scrub_storage_pool":                    {clsM, "nodes", 0},
	"list_volume_snapshots":                 {clsR, "nodes", unt},
	"create_volume_snapshot":                {clsM, "nodes", 0},
	"rollback_volume_snapshot":              {clsD, "nodes", 0},
	"list_node_threats":                     {clsR, "nodes", unt},
	"list_server_accounts":                  {clsR, "nodes", unt},
	"get_outage_report":                     {clsR, "system", unt},
	"list_new_log_patterns":                 {clsR, "apps", unt},
	"get_provider_status":                   {clsR, "system", unt},
	"get_network_device_snmp":               {clsR, "system", unt},
	"list_node_moves":                       {clsR, "nodes", unt},
	"list_teams":                            {clsR, "teams", 0},
	"list_team_members":                     {clsR, "teams", 0},
	"extend_preview":                        {clsM, "previews", unt | wg},
	"run_restore_drill":                     {clsM, "backups", wg},
	"list_apps":                             {clsR, "apps", 0},
	"pages":                                 {clsR, "apps", unt},
	"pages_manage":                          {clsM, "apps", outb},
	"get_app":                               {clsR, "apps", 0},
	"get_app_status":                        {clsR, "apps", unt},
	"get_app_timeline":                      {clsR, "apps", unt},
	"get_map":                               {clsR, "apps", unt},
	"get_app_egress_log":                    {clsR, "apps", unt},
	"get_app_pending_changes":               {clsR, "apps", 0},
	"get_container_changes":                 {clsR, "apps", sens | unt},
	"set_app_domains":                       {clsM, "domains", 0},
	"get_app_logs":                          {clsR, "logs", unt},
	"query_logs":                            {clsR, "logs", unt},
	"list_project_restore_points":           {clsR, "backups", unt},
	"create_project_restore_point":          {clsM, "backups", sens | wg},
	"get_update_center":                     {clsR, "system", unt},
	"get_ups_status":                        {clsR, "system", 0},
	"search_all_logs":                       {clsR, "logs", unt},
	"log_signatures":                        {clsR, "logs", unt},
	"get_app_env":                           {clsR, "apps", 0},
	"list_app_images":                       {clsR, "apps", 0},
	"list_deploys":                          {clsR, "deploys", unt},
	"get_deploy":                            {clsR, "deploys", unt},
	"wait_for_deploy":                       {clsR, "deploys", unt},
	"plan_change":                           {clsR, "apps", 0},
	"list_deploy_attempts":                  {clsR, "deploys", unt},
	"get_deploy_sbom":                       {clsR, "deploys", unt},
	"get_scan_exceptions_vex":               {clsR, "deploys", unt},
	"get_deploy_vulnerabilities":            {clsR, "deploys", unt},
	"list_failed_deploys":                   {clsR, "deploys", unt},
	"list_deployments":                      {clsR, "deploys", unt},
	"get_deploy_calendar":                   {clsR, "deploys", unt},
	"find_deploy":                           {clsR, "deploys", unt},
	"deployments_summary":                   {clsR, "deploys", 0},
	"get_deploy_freeze":                     {clsR, "deploys", 0},
	"get_app_schedule":                      {clsR, "scheduled", 0},
	"get_app_schedule_history":              {clsR, "scheduled", 0},
	"deploy_app":                            {clsM, "deploys", outb},
	"deploy_directory":                      {clsM, "deploys", outb | unt},
	"deploy_compose":                        {clsM, "deploys", outb},
	"list_compose_updates":                  {clsR, "deploys", unt},
	"apply_compose_updates":                 {clsM, "deploys", outb},
	"get_template_settings":                 {clsR, "deploys", 0},
	"reconfigure_template":                  {clsM, "deploys", outb},
	"install_template_on_database":          {clsM, "deploys", outb},
	"plan_compose_move":                     {clsR, "deploys", 0},
	"move_compose_stack":                    {clsD, "deploys", 0},
	"get_compose_move":                      {clsR, "deploys", 0},
	"list_compose_service_sizes":            {clsR, "deploys", 0},
	"follow_app":                            {clsM, "apps", 0},
	"unfollow_app":                          {clsM, "apps", 0},
	"set_compose_service_size":              {clsM, "deploys", 0},
	"plan_compose_clone":                    {clsR, "deploys", 0},
	"clone_compose_stack":                   {clsM, "deploys", outb},
	"deploy_template":                       {clsM, "deploys", outb},
	"rollback_app":                          {clsD, "deploys", 0},
	"rollback_app_to_deploy":                {clsD, "deploys", 0},
	"cancel_deploy":                         {clsD, "deploys", 0},
	"list_stacks":                           {clsR, "stacks", 0},
	"get_stack":                             {clsR, "stacks", 0},
	"plan_stack":                            {clsR, "stacks", 0},
	"apply_stack":                           {clsM, "stacks", 0},
	"get_canary":                            {clsR, "canary", 0},
	"start_canary":                          {clsD, "canary", 0},
	"promote_canary":                        {clsD, "canary", 0},
	"abort_canary":                          {clsD, "canary", 0},
	"restart_app":                           {clsM, "apps", 0},
	"list_app_commands":                     {clsR, "apps", unt},
	"scan_env_code":                         {clsR, "apps", unt},
	"list_app_refs":                         {clsR, "apps", sens},
	"list_secret_requests":                  {clsR, "apps", sens},
	"request_secret":                        {clsM, "apps", sens},
	"run_app_command":                       {clsD, "apps", unt},
	"retry_app_release":                     {clsM, "apps", 0},
	"resume_app":                            {clsM, "apps", 0},
	"retry_build":                           {clsM, "builds", 0},
	"retry_database_provision":              {clsM, "databases", 0},
	"restart_plugin":                        {clsM, pluginsGroup, 0},
	"replay_event_webhook_delivery":         {clsM, "webhooks", outb},
	"get_app_sleep":                         {clsR, "apps", unt},
	"set_app_sleep":                         {clsM, "apps", 0},
	"clone_app":                             {clsM, "apps", 0},
	"bulk_apps":                             {clsM, "apps", 0},
	"bulk_delete_apps":                      {clsD, "apps", 0},
	"compare_deploys":                       {clsR, "deploys", unt},
	"get_deploy_timeline":                   {clsR, "deploys", unt},
	"get_deploy_receipt":                    {clsR, "deploys", unt},
	"schedule_promote_if_healthy":           {clsM, "deploys", 0},
	"get_shipped_comments":                  {clsR, "deploys", 0},
	"set_shipped_comments":                  {clsM, "deploys", outb},
	"get_archive_source":                    {clsR, "deploys", 0},
	"set_archive_source":                    {clsM, "deploys", outb},
	"deploy_archive_source":                 {clsM, "deploys", outb},
	"get_deploy_gate":                       {clsR, "deploys", unt},
	"list_release_groups":                   {clsR, "deploys", unt},
	"deploy_release_group":                  {clsM, "deploys", outb},
	"rollback_release_group":                {clsD, "deploys", outb},
	"promote_app":                           {clsM, "deploys", 0},
	"preview_promote_app":                   {clsR, "deploys", 0},
	"list_deploy_approvals":                 {clsR, "deploys", unt},
	"get_deploy_approval":                   {clsR, "deploys", unt},
	"wait_for_deploy_approval":              {clsR, "deploys", unt},
	"approve_deploy_approval":               {clsM, "deploys", 0},
	"reject_deploy_approval":                {clsM, "deploys", 0},
	"get_app_git_source":                    {clsR, "apps", unt},
	"git_file_get":                          {clsR, "git", sens | unt},
	"git_file_put":                          {clsM, "git", outb | wg},
	"git_pr_open":                           {clsM, "git", outb | wg},
	"git_export_app":                        {clsM, "git", outb | wg},
	"get_app_hook_runs":                     {clsR, "apps", sens | unt},
	"get_domain_tls_cert_status":            {clsR, "domains", 0},
	"set_app_env":                           {clsM, "apps", sens},
	"unset_app_env":                         {clsM, "apps", sens},
	"list_databases":                        {clsR, "databases", 0},
	"get_database":                          {clsR, "databases", 0},
	"list_external_databases":               {clsR, "databases", 0},
	"list_external_database_backups":        {clsR, "backups", unt},
	"create_external_database_backup":       {clsM, "backups", outb},
	"preview_sqlite_move":                   {clsR, "databases", unt},
	"run_sqlite_move":                       {clsD, "databases", 0},
	"get_sql_report":                        {clsR, "databases", 0},
	"get_query_chart":                       {clsR, "databases", sens | unt},
	"get_schema_history":                    {clsR, "databases", unt},
	"set_sql_report":                        {clsM, "databases", outb},
	"list_database_users":                   {clsR, "databases", sens},
	"get_database_access":                   {clsR, "databases", sens},
	"get_database_reachability":             {clsR, "databases", 0},
	"get_database_password_rotation":        {clsR, "databases", sens},
	"list_database_engines":                 {clsR, "databases", 0},
	"get_database_resource_recommendation":  {clsR, "metrics", 0},
	"get_resource_recommendation":           {clsR, "metrics", 0},
	"get_analysis_report":                   {clsR, "metrics", flagUntrusted},
	resourceAdviceTool:                      {clsR, "metrics", 0},
	usageReportTool:                         {clsR, "metrics", 0},
	"cost_explorer":                         {clsR, "metrics", 0},
	"cost_budgets":                          {clsR, "metrics", 0},
	"search":                                {clsR, "search", unt},
	"search_actions":                        {clsR, "search", unt},
	"list_service_templates":                {clsR, "templates", 0},
	"get_service_template":                  {clsR, "templates", 0},
	"list_plugins":                          {clsR, pluginsGroup, 0},
	"get_plugin":                            {clsR, pluginsGroup, 0},
	"list_marketplace_plugins":              {clsR, pluginsGroup, 0},
	"list_nodes":                            {clsR, "nodes", 0},
	"get_node":                              {clsR, "nodes", 0},
	"get_node_health":                       {clsR, "nodes", unt},
	"get_node_status_history":               {clsR, "nodes", 0},
	"list_preview_environments":             {clsR, "previews", unt},
	"wait_for_preview":                      {clsR, "previews", unt},
	"get_migration_rehearsal":               {clsR, "databases", sens | unt},
	"rehearse_migration":                    {clsM, "databases", 0},
	"create_preview":                        {clsM, "previews", unt | outb | wg},
	"get_preview_idle_report":               {clsR, "previews", 0},
	"get_preview_queue":                     {clsR, "previews", unt},
	"reset_preview_data":                    {clsD, "previews", wg},
	"replay_requests_against_preview":       {clsM, "previews", unt | wg},
	"sweep_stale_preview_environments":      {clsD, "previews", 0},
	"list_alert_rules":                      {clsR, "alerts", 0},
	"get_slo_status":                        {clsR, "alerts", 0},
	"list_alert_silences":                   {clsR, "alerts", 0},
	"list_dashboards":                       {clsR, "dashboards", unt},
	"get_dashboard":                         {clsR, "dashboards", unt},
	"get_resilience_report":                 {clsR, "system", unt},
	"list_archives":                         {clsR, "system", 0},
	"get_encryption_key_status":             {clsR, "system", 0},
	"create_alert_silence":                  {clsM, "alerts", 0},
	"silence_alert_rule":                    {clsM, "alerts", 0},
	"copy_alert_rules":                      {clsM, "alerts", 0},
	"expire_alert_silence":                  {clsM, "alerts", 0},
	"list_maintenance_windows":              {clsR, "alerts", 0},
	"list_alert_history":                    {clsR, "alerts", unt},
	"get_status_page":                       {clsR, "alerts", 0},
	"list_status_incidents":                 {clsR, "alerts", 0},
	"list_monitors":                         {clsR, "alerts", 0},
	"get_monitor_results":                   {clsR, "alerts", unt},
	"list_deploy_policies":                  {clsR, "deploys", 0},
	"get_app_metrics":                       {clsR, "metrics", 0},
	"get_app_requests":                      {clsR, "metrics", 0},
	"get_app_traffic":                       {clsR, "metrics", 0},
	"diagnose_app_failure":                  {clsR, "diagnostics", unt},
	"get_server_context":                    {clsR, "diagnostics", unt},
	"get_attention":                         {clsR, "diagnostics", unt},
	"preflight_app":                         {clsR, "diagnostics", unt},
	"list_feature_flags":                    {clsR, "flags", 0},
	"get_feature_flag":                      {clsR, "flags", 0},
	"get_system_doctor":                     {clsR, "system", 0},
	"get_system_status":                     {clsR, "system", 0},
	"get_firewall_exposure":                 {clsR, "system", 0},
	"list_releases":                         {clsR, "system", unt | outb},
	"get_rollback_plan":                     {clsR, "system", unt},
	"list_upgrade_history":                  {clsR, "system", unt},
	"get_onboarding_status":                 {clsR, "system", 0},
	"prune_system":                          {clsD, "system", 0},
	"list_webhook_deliveries":               {clsR, "webhooks", unt},
	"list_backup_verifications":             {clsR, "backups", 0},
	"get_latest_backup_verification":        {clsR, "backups", 0},
	"get_database_pitr_status":              {clsR, "backups", 0},
	"list_backup_targets":                   {clsR, "backups", sens},
	"test_backup_target_connection":         {clsM, "backups", sens | outb},
	"connect_cloud_backup_target":           {clsM, "backups", sens | outb},
	"device_config_backups":                 {clsM, "backups", outb},
	"forecast_backup_storage":               {clsR, "backups", sens},
	"server_config_snapshots":               {clsM, "backups", sens},
	"list_control_plane_backups":            {clsR, "backups", 0},
	"create_control_plane_backup":           {clsM, "backups", sens},
	"verify_control_plane_backup":           {clsM, "backups", 0},
	"get_control_plane_dr_status":           {clsR, "backups", unt},
	"list_control_plane_offbox_backups":     {clsR, "backups", 0},
	"get_control_plane_drill_status":        {clsR, "backups", unt},
	"get_data_recovery_report":              {clsR, "backups", unt},
	"list_app_volume_backups":               {clsR, "backups", 0},
	"list_database_backups":                 {clsR, "backups", 0},
	"create_database_backup":                {clsM, "backups", 0},
	"create_volume_backup":                  {clsM, "backups", 0},
	"verify_backup":                         {clsM, "backups", 0},
	"set_database_backup_schedule":          {clsM, "backups", 0},
	"set_database_backup_paused":            {clsD, "backups", 0},
	"cancel_backup_run":                     {clsD, "backups", 0},
	"list_notification_channels":            {clsR, "notifications", sens},
	"list_notification_deliveries":          {clsR, "notifications", unt},
	"list_deploy_notify_targets":            {clsR, "notifications", sens},
	"list_audit_log":                        {clsR, "audit", unt},
	"list_agent_activity":                   {clsR, "audit", unt},
	"verify_audit_log":                      {clsR, "audit", 0},
	"list_inbox":                            {clsR, "inbox", unt},
	"simulate_placement":                    {clsR, "nodes", 0},
	"preview_move":                          {clsR, "nodes", 0},
	"get_fleet_summary":                     {clsR, "nodes", 0},
	"get_cdn_overview":                      {clsR, "metrics", 0},
	"whoami":                                {clsR, "account", 0},
	"get_my_access":                         {clsR, "account", 0},
	"list_my_sessions":                      {clsR, "account", sens},
	"list_my_tokens":                        {clsR, "account", sens},
	"list_my_activity":                      {clsR, "account", 0},
	"list_iam_policies":                     {clsR, "iam", 0},
	"get_iam_policy":                        {clsR, "iam", 0},
	"list_roles":                            {clsR, "iam", 0},
	"list_policy_templates":                 {clsR, "iam", 0},
	"simulate_iam_access":                   {clsR, "iam", 0},
	"get_iam_effective_permissions":         {clsR, "iam", 0},
	"analyze_iam_policies":                  {clsR, "iam", unt},
	"suggest_least_privilege":               {clsR, "iam", unt},
	"list_organizations":                    {clsR, "orgs", 0},
	"list_projects":                         {clsR, "orgs", 0},
	"list_registry_credentials":             {clsR, "registry", sens},
	"list_registry_credential_repositories": {clsR, "registry", sens | outb},
	"list_registry_credential_tags":         {clsR, "registry", sens | outb},
	"list_environments":                     {clsR, "environments", 0},
	"list_global_environments":              {clsR, "global-environments", 0},
	"move_app_environment":                  {clsM, "global-environments", 0},
	"preview_clone_environment":             {clsR, "environments", 0},
	"clone_environment":                     {clsM, "environments", 0},
	"list_domains":                          {clsR, "domains", 0},
	"get_app_network":                       {clsR, "domains", 0},
	"get_domain_maintenance_status":         {clsR, "domains", 0},
	"get_domain_redirect":                   {clsR, "domains", 0},
	"get_domain_error_pages":                {clsR, "domains", unt},
	"get_domain_wellknown_files":            {clsR, "domains", unt},
	"set_domain_wellknown_file":             {clsM, "domains", 0},
	"delete_domain_wellknown_file":          {clsD, "domains", 0},
	"check_domain_dns":                      {clsR, "domains", outb},
	"plan_import":                           {clsR, "imports", outb | unt},
	"get_migration_plan":                    {clsR, "databases", 0},
	"plan_k8s_cluster_import":               {clsR, "migrate", unt | outb},
	"plan_platform_import":                  {clsR, "migrate", unt | outb},
	"get_app_import_plan":                   {clsR, "migrate", unt},
	"get_app_import_exit_report":            {clsR, "migrate", unt},
	"get_migration_verify_report":           {clsR, "migrate", unt},
	"get_migration_job_status":              {clsR, "migrate", unt},
	"list_app_import_sessions":              {clsR, "migrate", 0},
	"get_app_import_cutover_plan":           {clsR, "migrate", unt},
	"list_app_import_cutover_runs":          {clsR, "migrate", unt},
	"list_database_data_copies":             {clsR, "migrate", unt},
	"get_security_reachability":             {clsR, "security", 0},
	"list_export_destinations":              {clsR, "security", unt},
	"get_template_requirements":             {clsR, "security", 0},
	"list_sso_connections":                  {clsR, "identity", 0},
	"get_scim_status":                       {clsR, "identity", 0},
	"list_sso_group_mappings":               {clsR, "identity", 0},
	"list_certificates":                     {clsR, "domains", 0},
	"get_internal_ca":                       {clsR, "domains", 0},
	"get_cloudflare_tunnel_status":          {clsR, "domains", outb},
	"get_app_log_drain":                     {clsR, "logs", sens},
	"list_storage_destinations":             {clsR, "logs", sens},
	"test_storage_destination":              {clsM, "logs", sens | outb},
	"list_log_archive_policies":             {clsR, "logs", 0},
	"set_log_archive_policy":                {clsM, "logs", outb},
	"start_log_archive_dump":                {clsM, "logs", outb},
	"list_log_archive_runs":                 {clsR, "logs", 0},
	"list_archived_logs":                    {clsR, "logs", unt},
	"get_image_inventory":                   {clsR, "images", 0},
	"preview_image_gc":                      {clsR, "images", 0},
	"apply_image_gc":                        {clsD, "images", 0},
	"list_builds":                           {clsR, "builds", unt},
	"get_buildkit_cache":                    {clsR, "builds", 0},
	"get_build_speed":                       {clsR, "builds", 0},
	"diff_build_log":                        {clsR, "builds", unt},
	"suggest_test_gate":                     {clsR, "builds", unt},
	"get_local_build_plan":                  {clsR, "builds", 0},
	"list_vulnerability_fixes":              {clsR, "apps", unt},
	"diff_release_packages":                 {clsR, "apps", unt},
	"open_vulnerability_fix_pr":             {clsM, "apps", outb | unt | wg},
	"apply_test_gate":                       {clsM, "builds", outb | unt | wg},
	"get_hub":                               {clsR, "pipelines", 0},
	"get_env_contract":                      {clsR, "apps", 0},
	"get_deploy_why":                        {clsR, "deploys", unt},
	"preview_build_cache_prune":             {clsR, "builds", 0},
	"apply_build_cache_prune":               {clsD, "builds", 0},
	"list_functions":                        {clsR, "functions", 0},
	"list_function_previews":                {clsR, "functions", unt},
	"list_zones":                            {clsR, "nodes", 0},
	"list_storage_buckets":                  {clsR, "storage", 0},
	"create_storage_bucket":                 {clsM, "storage", 0},
	"bind_storage_bucket":                   {clsM, "storage", 0},
	"unbind_storage_bucket":                 {clsD, "storage", 0},
	"presign_bucket_object":                 {clsR, "storage", sens},
	"list_database_links":                   {clsR, "databases", 0},
	"create_database":                       {clsM, "databases", 0},
	"link_database_app":                     {clsM, "databases", 0},
	"test_app_database_connection":          {clsM, "databases", 0},
	"get_build_cache":                       {clsR, "logs", 0},
	"get_janitor":                           {clsR, "system", 0},
	"set_build_cache":                       {clsM, "logs", outb},
	"get_oauth_providers":                   {clsR, "settings", sens},
	"get_email_settings":                    {clsR, "settings", sens},
	"ai_control_status":                     {clsR, "settings", 0},
	"list_scheduled_tasks":                  {clsR, "scheduled", 0},
	"get_scheduled_task":                    {clsR, "scheduled", unt},
	"list_models":                           {clsR, "models", 0},
	"get_model":                             {clsR, "models", 0},
	"list_gpu_nodes":                        {clsR, "models", 0},
	"preflight_model":                       {clsR, "models", 0},
	"list_model_cache":                      {clsR, "models", 0},
	"list_model_keys":                       {clsR, "models", 0},
	"revoke_model_key":                      {clsD, "models", 0},
	"get_model_usage":                       {clsR, "models", 0},
	"get_model_engine_metrics":              {clsR, "models", 0},
	"get_model_endpoint_health":             {clsR, "models", 0},
	"check_model_fit":                       {clsR, "models", 0},
	"get_model_logs":                        {clsR, "models", unt},
	"deploy_model":                          {clsM, "models", outb},
	"delete_model":                          {clsD, "models", 0},
	"restart_model":                         {clsM, "models", 0},
	"rotate_model_api_key":                  {clsM, "models", sens},
	"list_pipeline_runs":                    {clsR, "pipelines", unt},
	"list_all_pipeline_runs":                {clsR, "pipelines", unt},
	"explain_pipeline_run":                  {clsR, "pipelines", unt},
	"list_load_balancers":                   {clsR, "loadbalancer", 0},
	"get_app_load_balancer":                 {clsR, "loadbalancer", 0},
	"get_app_load_balancer_status":          {clsR, "loadbalancer", 0},
	"get_load_balancer_history":             {clsR, "loadbalancer", unt},
	"check_load_balancer":                   {clsM, "loadbalancer", 0},
	"set_load_balancer_upstream_state":      {clsM, "loadbalancer", 0},
	"set_app_load_balancer":                 {clsM, "loadbalancer", 0},
	"clear_app_load_balancer":               {clsD, "loadbalancer", 0},
	"export_app_load_balancer":              {clsR, "loadbalancer", 0},
	"plan_apply":                            {clsR, "iac", 0},
	"apply_resources":                       {clsD, "iac", 0},
	"lint_dockerfile":                       {clsR, "builds", 0},
	"restart_database":                      {clsM, "databases", 0},
	"stop_database":                         {clsD, "databases", 0},
	"start_database":                        {clsM, "databases", 0},
	"cordon_node":                           {clsM, "nodes", 0},
	"drain_node":                            {clsD, "nodes", 0},
	"create_alert_rule":                     {clsM, "alerts", 0},
	"list_event_webhooks":                   {clsR, "webhooks", 0},
	"test_event_webhook":                    {clsM, "webhooks", outb},
	"run_scheduled_task":                    {clsD, "scheduled", 0},
	"restore_database_as_new":               {clsM, "backups", unt | wg},
	"restore_volume_as_new":                 {clsM, "backups", unt | wg},
	"redeploy_preview":                      {clsM, "previews", unt | wg},
	"wake_preview":                          {clsM, "previews", unt | wg},
	"stop_preview":                          {clsM, "previews", unt | wg},
	"teardown_preview":                      {clsD, "previews", wg},
	"run_held_preview":                      {clsD, "previews", unt | wg},
	"get_go_live":                           {clsR, "domains", unt},
	"plan_go_live":                          {clsR, "domains", unt},
	"run_go_live":                           {clsD, "domains", outb | unt | wg},
	"renew_domain_certificate":              {clsD, "domains", outb | unt | wg},
	"add_scheduled_task":                    {clsD, "scheduled", unt | wg},
	"update_scheduled_task":                 {clsD, "scheduled", unt | wg},
}

// Lookup returns a tool's classification.
func Lookup(name string) (Meta, bool) {
	m, ok := toolTable[name]
	return m, ok
}

// Groups returns every toolset name, sorted.
func Groups() []string {
	seen := map[string]struct{}{}
	for _, m := range toolTable {
		seen[m.Group] = struct{}{}
	}
	names := make([]string, 0, len(seen))
	for g := range seen {
		names = append(names, g)
	}
	sort.Strings(names)
	return names
}

// annotationsFor treats an unclassified name as destructive and sensitive
// so it fails safe until TestEveryToolClassified forces a table entry.
func annotationsFor(name string) (*mcp.ToolAnnotations, map[string]any) {
	m, ok := toolTable[name]
	if !ok {
		m = Meta{Class: ClassDestructive, flags: sens | outb}
	}
	open := m.Outbound()
	a := &mcp.ToolAnnotations{
		ReadOnlyHint:  m.Class == ClassRead,
		OpenWorldHint: &open,
	}
	if m.Class != ClassRead {
		destructive := m.Class == ClassDestructive
		a.DestructiveHint = &destructive
		a.IdempotentHint = strings.HasPrefix(name, "set_")
	}
	meta := map[string]any{}
	if m.Sensitive() {
		meta[MetaSensitiveKey] = true
	}
	if m.Untrusted() {
		meta[MetaUntrustedKey] = true
	}
	if len(meta) == 0 {
		meta = nil
	}
	return a, meta
}

// addTool registers a tool with annotations derived from toolTable.
func addTool[In, Out any](s *mcp.Server, t *mcp.Tool, h mcp.ToolHandlerFor[In, Out]) {
	t.Annotations, t.Meta = annotationsFor(t.Name)
	if m, ok := toolTable[t.Name]; ok && m.Untrusted() {
		h = wrapUntrustedResult(t.Name, h)
	}
	if t.OutputSchema == nil {
		if slim := slimOutputSchema[Out](t.Name); slim != nil {
			t.OutputSchema = slim
		}
	}
	mcp.AddTool(s, t, withAgentClient(withForbiddenHint(t.Name, h)))
}

// withAgentClient reports the calling MCP client's name and version on every
// API request the tool makes, so audit entries can record it.
func withAgentClient[In, Out any](h mcp.ToolHandlerFor[In, Out]) mcp.ToolHandlerFor[In, Out] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		if req != nil && req.Session != nil {
			if p := req.Session.InitializeParams(); p != nil && p.ClientInfo != nil {
				ctx = apiclient.WithAgentClient(ctx, p.ClientInfo.Name, p.ClientInfo.Version)
			}
		}
		return h(withProgress(ctx, req), req, in)
	}
}
