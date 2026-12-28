import type { ComponentType } from 'react'
import { ApplyAdviceAction } from './ApplyAdviceAction'
import { DeployNowAction } from './DeployNowAction'
import { ExternalStartAction } from './ExternalStartAction'
import { OpenFixPageAction } from './OpenFixPageAction'
import { RotateGitTokenAction } from './RotateGitTokenAction'
import { RotateSecretAction } from './RotateSecretAction'
import { EndMaintenanceAction } from './EndMaintenanceAction'
import { ProtectAllAction } from './ProtectAllAction'
import { RebuildAllAction } from './RebuildAllAction'
import { RedeployAction } from './RedeployAction'
import { RedeployPreviewAction } from './RedeployPreviewAction'
import { RerunPipelineAction } from './RerunPipelineAction'
import { RestartPluginAction } from './RestartPluginAction'
import { ResendWebhookAction } from './ResendWebhookAction'
import { ResumeQueueAction } from './ResumeQueueAction'
import { ResumeSqlScheduleAction } from './ResumeSqlScheduleAction'
import { RunDrillAgainAction } from './RunDrillAgainAction'
import { RunOverdueBackupAction } from './RunOverdueBackupAction'
import { RunServiceBackupAction } from './RunServiceBackupAction'
import { RunTaskAction } from './RunTaskAction'
import { TestChannelAction } from './TestChannelAction'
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
  offline_drive_stale: OpenFixPageAction,
  lan_address_moved: OpenFixPageAction,
  disk_unused_space: OpenFixPageAction,
}

// ref: cead6c4a7e89
