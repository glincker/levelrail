import type { ComponentType } from 'react'
import { ApplyAdviceAction } from './ApplyAdviceAction'
import { DeployNowAction } from './DeployNowAction'
import { ExternalStartAction } from './ExternalStartAction'
import { OpenFixPageAction } from './OpenFixPageAction'
import { RotateGitTokenAction } from './RotateGitTokenAction'
import { RotateSecretAction } from './RotateSecretAction'
import { EndMaintenanceAction } from './EndMaintenanceAction'
import { NodeCapacityAction } from './NodeCapacityAction'
import { ProtectAllAction } from './ProtectAllAction'
import { RebuildAllAction } from './RebuildAllAction'
import { RedeployAction } from './RedeployAction'
import { RedeployPreviewAction } from './RedeployPreviewAction'
import { RerunPipelineAction } from './RerunPipelineAction'
import { RestartPluginAction } from './RestartPluginAction'
import { ResendWebhookAction } from './ResendWebhookAction'
import { ResumeQueueAction } from './ResumeQueueAction'
import { ResumeSqlScheduleAction } from './ResumeSqlScheduleAction'
import { ResumeStatusWebhookAction } from './ResumeStatusWebhookAction'
import { RunDrillAgainAction } from './RunDrillAgainAction'
import { RunScheduleAction } from './RunScheduleAction'
import { RunSqlScheduleAction } from './RunSqlScheduleAction'
import { VerifyBackupAction } from './VerifyBackupAction'
import { RunOverdueBackupAction } from './RunOverdueBackupAction'
import { RunServiceBackupAction } from './RunServiceBackupAction'
import { RunTaskAction } from './RunTaskAction'
import { EnableTaskAction } from './EnableTaskAction'
import { ResumeMonitorAction } from './ResumeMonitorAction'
import { ResumePausedBackupAction } from './ResumePausedBackupAction'
import { TestChannelAction } from './TestChannelAction'
import { ApplySecurityPatchesAction } from './ApplySecurityPatchesAction'
import { DrainStoppedAction } from './DrainStoppedAction'
import { FixAddressAction } from './FixAddressAction'
import { RebuildIndexesAction } from './RebuildIndexesAction'
import { RecreateReadCopyAction } from './RecreateReadCopyAction'
import { RemoveExpiredTokensAction } from './RemoveExpiredTokensAction'
import { RestartPendingAction } from './RestartPendingAction'
import { RevokeUnusedTokenAction } from './RevokeUnusedTokenAction'
import { RunRehearsalAction } from './RunRehearsalAction'
import { RetryUpgradeAction } from './RetryUpgradeAction'
import { RunRestoreTestsAction } from './RunRestoreTestsAction'
import { ExtendSecurityTxtAction } from './ExtendSecurityTxtAction'
import { RetryCertAction } from './RetryCertAction'
import { RefreshPluginSourcesAction } from './RefreshPluginSourcesAction'
import { RefreshStackSyncAction } from './RefreshStackSyncAction'
import { RollbackAfterErrorsAction } from './RollbackAfterErrorsAction'
import { RotateWebhookAction } from './RotateWebhookAction'
import { ResendBucketWebhookAction } from './ResendBucketWebhookAction'
import { RunSleepScheduleAction } from './RunSleepScheduleAction'
import { AddSwapAction } from './AddSwapAction'
import { RaiseLogBudgetAction } from './RaiseLogBudgetAction'
import { SendMissedLogsAction } from './SendMissedLogsAction'
import { SyncPipelineAction } from './SyncPipelineAction'
import { RunBucketExpiryAction } from './RunBucketExpiryAction'
import { RetryFunctionQueueAction } from './RetryFunctionQueueAction'
import { ApprovePipelineAction } from './ApprovePipelineAction'
import { RetryMailAction } from './RetryMailAction'
import { UpdateLogDrainAction } from './UpdateLogDrainAction'
import type { FixActionProps } from './shared'

/** One in-place fix per attention feed kind (internal/attention). */
export const FIX_ACTIONS: Partial<
  Record<string, ComponentType<FixActionProps>>
> = {
  deploy_interrupted: RedeployAction,
  build_queue_paused: ResumeQueueAction,
  scheduled_task_failing: RunTaskAction,
  backup_paused: ResumePausedBackupAction,
  monitor_paused: ResumeMonitorAction,
  task_disabled: EnableTaskAction,
  sql_schedule_paused: ResumeSqlScheduleAction,
  plugin_down: RestartPluginAction,
  base_image_rebuild: RebuildAllAction,
  notification_channel_failing: TestChannelAction,
  maintenance_long: EndMaintenanceAction,
  backup_unprotected: ProtectAllAction,
  event_webhook_dead: ResendWebhookAction,
  service_backup_failed: RunServiceBackupAction,
  pipeline_failed: RerunPipelineAction,
  secret_rotation_due: RotateSecretAction,
  secret_rotation_failed: RotateSecretAction,
  resource_advice: ApplyAdviceAction,
  git_token_expiring: RotateGitTokenAction,
  backup_overdue: RunOverdueBackupAction,
  restore_drill_failed: RunDrillAgainAction,
  preview_stuck: RedeployPreviewAction,
  external_app_down: ExternalStartAction,
  scheduled_deploy_missed: DeployNowAction,
  smoke_failed: OpenFixPageAction,
  stack_apply_failed: OpenFixPageAction,
  publish_lock_waiting: OpenFixPageAction,
  node_reboot_pending: OpenFixPageAction,
  node_capacity: NodeCapacityAction,
  offline_drive_stale: OpenFixPageAction,
  lan_address_moved: OpenFixPageAction,
  disk_unused_space: OpenFixPageAction,
  status_webhook_paused: ResumeStatusWebhookAction,
  wal_ship_failing: OpenFixPageAction,
  backup_target_failing: OpenFixPageAction,
  forge_status_failing: OpenFixPageAction,
  autoscale_stuck: OpenFixPageAction,
  restore_failed: OpenFixPageAction,
  move_failed: OpenFixPageAction,
  db_security_updates: ApplySecurityPatchesAction,
  app_address_broken: FixAddressAction,
  node_drain_stopped: DrainStoppedAction,
  self_upgrade_failed: RetryUpgradeAction,
  database_collation: RebuildIndexesAction,
  database_copy_broken: RecreateReadCopyAction,
  token_expired: RemoveExpiredTokensAction,
  backup_restore_unproven: RunRestoreTestsAction,
  security_txt_expiry: ExtendSecurityTxtAction,
  domain_cert_failed: RetryCertAction,
  webhook_rejected: RotateWebhookAction,
  stack_sync_failed: RefreshStackSyncAction,
  stack_sync_pending: RefreshStackSyncAction,
  plugin_source_failing: RefreshPluginSourcesAction,
  errors_after_deploy: RollbackAfterErrorsAction,
  env_changed: RestartPendingAction,
  backup_recovery_rehearsal: RunRehearsalAction,
  token_unused: RevokeUnusedTokenAction,
  sleep_schedule_failing: RunSleepScheduleAction,
  bucket_webhook_failing: ResendBucketWebhookAction,
  auto_promote_failed: OpenFixPageAction,
  log_budget_near: RaiseLogBudgetAction,
  host_pressure: AddSwapAction,
  log_drain_missed: SendMissedLogsAction,
  log_drain_failing: UpdateLogDrainAction,
  backup_verify_failed: VerifyBackupAction,
  sql_schedule_failing: RunSqlScheduleAction,
  schedule_failing: RunScheduleAction,
  pipeline_sync_failing: SyncPipelineAction,
  bucket_expiry_failing: RunBucketExpiryAction,
  function_queue: RetryFunctionQueueAction,
  pipeline_approval: ApprovePipelineAction,
  mail_stuck: RetryMailAction,
}

// ref: cead6c4a7e89
