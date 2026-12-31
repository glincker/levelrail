import { z } from 'zod'
import {
  ArchiveGlassIcon,
  BatteryGlassIcon,
  CountdownGlassIcon,
  CpuGlassIcon,
  GaugeGlassIcon,
  GlobeGlassIcon,
  MailGlassIcon,
  NetworkGlassIcon,
  RocketGlassIcon,
  RotateCcwGlassIcon,
  ServerGlassIcon,
  ShieldAlertGlassIcon,
  WrenchGlassIcon,
} from '@thesvg/ui-react'
import { isDatabaseRuleKind } from '@/lib/databaseRuleKinds'
import {
  TRAFFIC_DROP_KIND,
  isDaysOnlyKind,
  domainFromResourceId,
  isTrafficWindowValid,
  trafficResourceId,
} from '@/lib/alertTrafficKinds'
import { alertLibT } from './notificationChannelForm'
import { sloConfigFromForm } from '../queries/sloPreview'
import { isScheduledTaskKind } from '../types/alerts'
import type {
  AlertRule,
  AlertRuleKind,
  Comparator,
  CreateAlertRuleRequest,
} from '../types/alerts'

// Client-side sanity check only; the server's time.ParseDuration is the
// real validator and its error is still surfaced on submit.
export const GO_DURATION_REGEX = /^-?(\d+(\.\d+)?(ns|us|µs|ms|s|m|h))+$/

interface AlertKindOption {
  value: AlertRuleKind
  readonly label?: string
  Icon: typeof GaugeGlassIcon
}

// A getter, so the label follows the current language.
function labeled(
  value: AlertRuleKind,
  Icon: typeof GaugeGlassIcon,
): AlertKindOption {
  return {
    value,
    Icon,
    get label() {
      return alertLibT(`kinds.${value}`)
    },
  }
}

export const ALERT_KIND_OPTIONS: AlertKindOption[] = [
  labeled('threshold', GaugeGlassIcon),
  labeled('crashloop', RotateCcwGlassIcon),
  { value: 'oom_killed', Icon: CpuGlassIcon },
  labeled('cert_expiry', ShieldAlertGlassIcon),
  { value: 'cert_served_mismatch', Icon: ShieldAlertGlassIcon },
  labeled('patch_status', WrenchGlassIcon),
  labeled('scheduled_task_failure', CountdownGlassIcon),
  labeled('scheduled_task_missed', CountdownGlassIcon),
  labeled('scheduled_task_running_long', CountdownGlassIcon),
  { value: 'job_failing', Icon: CountdownGlassIcon },
  { value: 'node_disk_space', Icon: ServerGlassIcon },
  labeled('node_resource_usage', CpuGlassIcon),
  labeled('domain_health', GlobeGlassIcon),
  labeled('backup_missing', ArchiveGlassIcon),
  {
    value: 'database_disk_high',
    Icon: ArchiveGlassIcon,
  },
  {
    value: 'database_connections_high',
    Icon: ArchiveGlassIcon,
  },
  {
    value: 'database_down',
    Icon: ArchiveGlassIcon,
  },
  {
    value: 'database_backup_stale',
    Icon: ArchiveGlassIcon,
  },
  labeled('node_offline', ServerGlassIcon),
  { value: 'mesh_link_down', Icon: NetworkGlassIcon },
  labeled('node_cert_expiring', ServerGlassIcon),
  labeled('control_plane_backup_stale', ArchiveGlassIcon),
  labeled('log_archive_stale', ArchiveGlassIcon),
  labeled('slo_burn', GaugeGlassIcon),
  labeled('version_skew', RocketGlassIcon),
  labeled('budget_threshold', GaugeGlassIcon),
  {
    value: 'email_delivery_failing',
    Icon: MailGlassIcon,
  },
  { value: 'cleanup_failing', Icon: ArchiveGlassIcon },
  { value: 'ups_on_battery', Icon: BatteryGlassIcon },
  { value: 'deploy_failed', Icon: RocketGlassIcon },
  { value: 'monitor_down', Icon: GlobeGlassIcon },
  { value: 'monitor_unknown', Icon: GlobeGlassIcon },
  { value: 'domain_traffic_drop', Icon: GaugeGlassIcon },
  { value: 'parked_domain_cert_expiry', Icon: ShieldAlertGlassIcon },
  { value: 'domain_registration_expiry', Icon: GlobeGlassIcon },
  labeled('deploy_duration_regression', GaugeGlassIcon),
  { value: 'secret_expiring', Icon: ShieldAlertGlassIcon },
  { value: 'cost_anomaly', Icon: GaugeGlassIcon },
  labeled('queue_backlog', GaugeGlassIcon),
  labeled('queue_failures', GaugeGlassIcon),
  labeled('replica_lag', ArchiveGlassIcon),
  labeled('backup_duration', ArchiveGlassIcon),
]

function comparatorOption(value: Comparator, key: string) {
  return {
    value,
    get label() {
      return alertLibT(`comparators.${key}`)
    },
  }
}

export const ALERT_COMPARATOR_OPTIONS = [
  comparatorOption('>', 'gt'),
  comparatorOption('<', 'lt'),
  comparatorOption('>=', 'gte'),
  comparatorOption('<=', 'lte'),
]

const requiredNumber = {
  error: () => alertLibT('validation.number'),
}

// One flat form model for every kind: fields stay registered and only the
// selected kind's fields are validated and sent.
const DATABASE_RESOURCE_PREFIX = 'database:'

const databaseResourceId = (name: string | undefined) =>
  name ? DATABASE_RESOURCE_PREFIX + name : undefined

const databaseFromResourceId = (id: string | undefined) =>
  id?.startsWith(DATABASE_RESOURCE_PREFIX)
    ? id.slice(DATABASE_RESOURCE_PREFIX.length)
    : ''

export const alertRuleFormSchema = z
  .object({
    name: z
      .string()
      .trim()
      .min(1, { error: () => alertLibT('validation.nameRequired') }),
    kind: z.enum([
      'threshold',
      'crashloop',
      'oom_killed',
      'cert_expiry',
      'cert_served_mismatch',
      'patch_status',
      'scheduled_task_failure',
      'scheduled_task_missed',
      'scheduled_task_running_long',
      'job_failing',
      'node_disk_space',
      'node_resource_usage',
      'domain_health',
      'backup_missing',
      'database_disk_high',
      'database_connections_high',
      'database_down',
      'database_backup_stale',
      'node_offline',
      'mesh_link_down',
      'node_cert_expiring',
      'control_plane_backup_stale',
      'log_archive_stale',
      'slo_burn',
      'version_skew',
      'budget_threshold',
      'email_delivery_failing',
      'cleanup_failing',
      'ups_on_battery',
      'deploy_failed',
      'monitor_down',
      'monitor_unknown',
      'domain_traffic_drop',
      'parked_domain_cert_expiry',
      'domain_registration_expiry',
      'deploy_duration_regression',
      'secret_expiring',
      'cost_anomaly',
      'queue_backlog',
      'queue_failures',
      'replica_lag',
      'backup_duration',
    ]),
    metric: z.string().trim(),
    comparator: z.enum(['>', '<', '>=', '<=']),
    threshold: z.coerce.number(requiredNumber),
    forDuration: z.string().trim(),
    restartCountThreshold: z.coerce.number(requiredNumber),
    restartWindow: z.string().trim(),
    trafficDomain: z.string().trim(),
    thresholdDatabase: z.string().optional(),
    scheduledTaskId: z.string(),
    backupResourceKind: z.enum(['database', 'volume', '']),
    backupDatabaseName: z.string(),
    backupVolumeName: z.string(),
    sloObjective: z.enum(['availability', 'latency']),
    sloTarget: z.coerce.number(requiredNumber),
    sloLatencyMs: z.coerce.number(requiredNumber),
    channelId: z.string(),
    enabled: z.boolean(),
  })
  .superRefine((data, ctx) => {
    // cert_expiry, patch_status, node_disk_space, and node_resource_usage
    // need none of the threshold/crashloop fields: they watch every
    // certificate, every node's patch status, every node's disk usage, or
    // every node's CPU/memory usage, on the control plane platform-wide,
    // not a metric or a restart count.
    if (
      data.kind === 'cert_expiry' ||
      data.kind === 'cert_served_mismatch' ||
      data.kind === 'patch_status' ||
      data.kind === 'node_disk_space' ||
      data.kind === 'node_resource_usage' ||
      data.kind === 'node_offline' ||
      data.kind === 'mesh_link_down' ||
      data.kind === 'node_cert_expiring' ||
      data.kind === 'control_plane_backup_stale' ||
      data.kind === 'log_archive_stale' ||
      data.kind === 'version_skew' ||
      data.kind === 'email_delivery_failing' ||
      data.kind === 'cleanup_failing' ||
      data.kind === 'ups_on_battery' ||
      data.kind === 'deploy_failed' ||
      data.kind === 'job_failing' ||
      data.kind === 'monitor_down' ||
      data.kind === 'monitor_unknown' ||
      data.kind === 'deploy_duration_regression' ||
      data.kind === 'secret_expiring' ||
      data.kind === 'cost_anomaly' ||
      data.kind === 'budget_threshold' ||
      data.kind === 'replica_lag' ||
      data.kind === 'backup_duration'
    ) {
      return
    }

    if (data.kind === 'queue_backlog' || data.kind === 'queue_failures') {
      if (!data.metric.startsWith('queue:')) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.chooseQueue'),
          path: ['metric'],
        })
      }
      if (!Number.isInteger(data.threshold) || data.threshold < 0) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.zeroOrMore'),
          path: ['threshold'],
        })
      }
      // Failures are counted within a window, so it cannot be left empty.
      const needed = data.kind === 'queue_failures' || data.forDuration !== ''
      if (needed && !GO_DURATION_REGEX.test(data.forDuration)) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.duration', { example: '5m, 10m' }),
          path: ['forDuration'],
        })
      }
      return
    }

    if (isDaysOnlyKind(data.kind)) {
      if (!Number.isInteger(data.threshold) || data.threshold < 1) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.wholeDays'),
          path: ['threshold'],
        })
      }
      return
    }

    if (data.kind === TRAFFIC_DROP_KIND) {
      if (data.forDuration && !isTrafficWindowValid(data.forDuration)) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.trafficWindow'),
          path: ['forDuration'],
        })
      }
      if (!(data.threshold >= 0 && data.threshold <= 100)) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.between', { max: 100 }),
          path: ['threshold'],
        })
      }
      if (
        !Number.isInteger(data.restartCountThreshold) ||
        data.restartCountThreshold < 1
      ) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.wholeNumber'),
          path: ['restartCountThreshold'],
        })
      }
      return
    }

    if (data.kind === 'threshold') {
      if (!data.metric) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.metricRequired'),
          path: ['metric'],
        })
      }
      if (data.forDuration && !GO_DURATION_REGEX.test(data.forDuration)) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.duration', { example: '2m, 30s' }),
          path: ['forDuration'],
        })
      }
      return
    }

    // domain_health needs no required fields either: it watches every
    // domain already configured on this app. for_duration is still
    // optional here, the same debounce threshold's own uses.
    if (data.kind === 'domain_health') {
      if (data.forDuration && !GO_DURATION_REGEX.test(data.forDuration)) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.duration', { example: '2m, 30s' }),
          path: ['forDuration'],
        })
      }
      return
    }

    if (data.kind === 'slo_burn') {
      if (!(data.sloTarget >= 50 && data.sloTarget < 100)) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.sloTarget'),
          path: ['sloTarget'],
        })
      }
      if (data.sloObjective === 'latency' && !(data.sloLatencyMs >= 5)) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.sloLatency'),
          path: ['sloLatencyMs'],
        })
      }
      return
    }

    if (isScheduledTaskKind(data.kind)) {
      if (!data.scheduledTaskId) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.chooseTask'),
          path: ['scheduledTaskId'],
        })
      }
      if (
        !Number.isInteger(data.restartCountThreshold) ||
        data.restartCountThreshold <= 0
      ) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.wholeNumber'),
          path: ['restartCountThreshold'],
        })
      }
      return
    }

    if (isDatabaseRuleKind(data.kind)) {
      if (!data.backupDatabaseName) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.chooseDatabase'),
          path: ['backupDatabaseName'],
        })
      }
      const max = data.kind === 'database_backup_stale' ? 8760 : 100
      if (
        data.kind !== 'database_down' &&
        (data.threshold < 0 || data.threshold > max)
      ) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.between', { max }),
          path: ['threshold'],
        })
      }
      return
    }

    if (data.kind === 'backup_missing') {
      if (!data.backupResourceKind) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.chooseWatch'),
          path: ['backupResourceKind'],
        })
      } else if (
        data.backupResourceKind === 'database' &&
        !data.backupDatabaseName
      ) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.chooseDatabase'),
          path: ['backupDatabaseName'],
        })
      } else if (
        data.backupResourceKind === 'volume' &&
        !data.backupVolumeName
      ) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.chooseVolume'),
          path: ['backupVolumeName'],
        })
      }
      if (data.forDuration && !GO_DURATION_REGEX.test(data.forDuration)) {
        ctx.addIssue({
          code: 'custom',
          message: alertLibT('validation.duration', { example: '6h' }),
          path: ['forDuration'],
        })
      }
      return
    }

    if (
      !Number.isInteger(data.restartCountThreshold) ||
      data.restartCountThreshold <= 0
    ) {
      ctx.addIssue({
        code: 'custom',
        message: alertLibT('validation.wholeNumber'),
        path: ['restartCountThreshold'],
      })
    }
    if (!data.restartWindow) {
      ctx.addIssue({
        code: 'custom',
        message: alertLibT('validation.windowRequired'),
        path: ['restartWindow'],
      })
    } else if (!GO_DURATION_REGEX.test(data.restartWindow)) {
      ctx.addIssue({
        code: 'custom',
        message: alertLibT('validation.duration', { example: '5m' }),
        path: ['restartWindow'],
      })
    }
  })

// z.coerce.number() has a wider input type (unknown, since it accepts
// whatever a raw <input type="number"> gives it) than output type
// (number), so the form's field-value type (what register/defaultValues
// bind to) and its post-validation submit type have to be declared
// separately: z.input for the former, z.output for the latter. Passing
// only z.infer (the output type) to useForm's generic, which is what
// every other form in this codebase does, does not typecheck here

// z.coerce.number() has a wider input than output type, so useForm needs
// both generics declared separately.
export type AlertRuleFormInput = z.input<typeof alertRuleFormSchema>
export type AlertRuleFormOutput = z.output<typeof alertRuleFormSchema>

export const ALERT_RULE_DEFAULT_VALUES: AlertRuleFormInput = {
  name: '',
  kind: 'threshold',
  metric: '',
  comparator: '>',
  threshold: 80,
  forDuration: '2m',
  restartCountThreshold: 5,
  restartWindow: '5m',
  trafficDomain: '',
  thresholdDatabase: '',
  scheduledTaskId: '',
  backupResourceKind: '',
  backupDatabaseName: '',
  backupVolumeName: '',
  sloObjective: 'availability',
  sloTarget: 99.9,
  sloLatencyMs: 300,
  channelId: '',
  enabled: true,
}

// A PUT replaces the whole rule, so edit callers pass the noise settings
// the form does not edit via extra to keep saving from resetting them.
export function buildAlertRuleRequest(
  values: AlertRuleFormOutput,
  appName: string,
  extra: Partial<CreateAlertRuleRequest> = {},
): CreateAlertRuleRequest {
  const req: CreateAlertRuleRequest = {
    name: values.name.trim(),
    kind: values.kind,
    channel_id: values.channelId || undefined,
    enabled: values.enabled,
    ...extra,
  }
  if (values.kind === TRAFFIC_DROP_KIND) {
    req.resource_id = trafficResourceId(appName, values.trafficDomain)
    req.for_duration = values.forDuration.trim() || undefined
    req.threshold = values.threshold
    req.restart_count_threshold = values.restartCountThreshold
  } else if (isDaysOnlyKind(values.kind)) {
    req.threshold = values.threshold
  } else if (
    values.kind === 'queue_backlog' ||
    values.kind === 'queue_failures'
  ) {
    req.metric = values.metric
    req.threshold = values.threshold
    req.for_duration = values.forDuration.trim() || undefined
  } else if (values.kind === 'threshold') {
    // Kept when undefined: an edit sends it as empty, moving the rule back to the app.
    req.resource_id = databaseResourceId(values.thresholdDatabase)
    req.metric = values.metric.trim()
    req.comparator = values.comparator
    req.threshold = values.threshold
    req.for_duration = values.forDuration.trim() || undefined
  } else if (values.kind === 'crashloop' || values.kind === 'oom_killed') {
    req.restart_count_threshold = values.restartCountThreshold
    req.restart_window = values.restartWindow.trim()
  } else if (isScheduledTaskKind(values.kind)) {
    req.scheduled_task_id = values.scheduledTaskId
    req.restart_count_threshold = values.restartCountThreshold
  } else if (
    values.kind === 'domain_health' ||
    values.kind === 'control_plane_backup_stale' ||
    values.kind === 'log_archive_stale'
  ) {
    req.for_duration = values.forDuration.trim() || undefined
  } else if (values.kind === 'slo_burn') {
    req.slo = sloConfigFromForm(
      values.sloObjective,
      values.sloTarget,
      values.sloLatencyMs,
    )
  } else if (isDatabaseRuleKind(values.kind)) {
    req.backup_database_name = values.backupDatabaseName
    if (values.kind !== 'database_down') {
      req.threshold = values.threshold
    }
  } else if (values.kind === 'backup_missing') {
    req.backup_resource_kind = values.backupResourceKind || undefined
    req.for_duration = values.forDuration.trim() || undefined
    if (values.backupResourceKind === 'database') {
      req.backup_database_name = values.backupDatabaseName
    } else if (values.backupResourceKind === 'volume') {
      // A volume's owning service is always this same app in this
      // codebase's single-service-per-app model, so backup_service_name
      // is set here rather than exposed as its own form field.
      req.backup_service_name = appName
      req.backup_volume_name = values.backupVolumeName
    }
  }
  return req
}

export function alertRuleToFormValues(rule: AlertRule): AlertRuleFormInput {
  return {
    name: rule.name,
    kind: rule.kind as AlertRuleFormInput['kind'],
    metric: rule.metric ?? '',
    comparator: rule.comparator ?? '>',
    threshold: rule.threshold,
    forDuration: rule.for_duration ?? '',
    restartCountThreshold: rule.restart_count_threshold,
    restartWindow: rule.restart_window ?? '',
    trafficDomain: domainFromResourceId(rule.resource_id),
    thresholdDatabase: databaseFromResourceId(rule.resource_id),
    scheduledTaskId: rule.scheduled_task_id ?? '',
    backupResourceKind: rule.backup_resource_kind ?? '',
    backupDatabaseName: rule.backup_database_name ?? '',
    backupVolumeName: rule.backup_volume_name ?? '',
    sloObjective: rule.slo?.objective ?? 'availability',
    sloTarget: rule.slo?.target ?? 99.9,
    sloLatencyMs: rule.slo?.latency_ms ?? 300,
    channelId: rule.channel_id ?? '',
    enabled: rule.enabled,
  }
}
