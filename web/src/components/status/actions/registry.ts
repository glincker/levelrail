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
import { RunOverdueBackupAction } from './RunOverdueBackupAction'
import { RunServiceBackupAction } from './RunServiceBackupAction'
import { RunTaskAction } from './RunTaskAction'
import { TestChannelAction } from './TestChannelAction'
import { ApplySecurityPatchesAction } from './ApplySecurityPatchesAction'
import { DrainStoppedAction } from './DrainStoppedAction'
import { FixAddressAction } from './FixAddressAction'
import { RebuildIndexesAction } from './RebuildIndexesAction'
import { RecreateReadCopyAction } from './RecreateReadCopyAction'
import { RemoveExpiredTokensAction } from './RemoveExpiredTokensAction'
import { RetryUpgradeAction } from './RetryUpgradeAction'
import { RunRestoreTestsAction } from './RunRestoreTestsAction'
import { ExtendSecurityTxtAction } from './ExtendSecurityTxtAction'
import { RetryCertAction } from './RetryCertAction'
import { RefreshPluginSourcesAction } from './RefreshPluginSourcesAction'
import { RefreshStackSyncAction } from './RefreshStackSyncAction'
import { RollbackAfterErrorsAction } from './RollbackAfterErrorsAction'
import { RotateWebhookAction } from './RotateWebhookAction'
import type { FixActionProps } from './shared'

/** One in-place fix per attention feed kind (internal/attention). */
export const FIX_ACTIONS: Partial<
  Record<string, ComponentType<FixActionProps>>
> = {
  deploy_interrupted: RedeployAction,
  build_queue_paused: ResumeQueueAction,
  scheduled_task_failing: RunTaskAction,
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
  forge_status_failing: OpenFixPageAction,
  autoscale_stuck: OpenFixPageAction,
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
}

// ref: cead6c4a7e89
