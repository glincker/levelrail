import { formatDate } from '@/lib/formatDate'
import { useQuery, type UseQueryResult } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useAppDevices } from '../../queries/appDevices'
import { useAppExpiry } from '../../queries/appExpiry'
import { useAppRestartSchedule } from '../../queries/appRestartSchedule'
import { useAppWorkloadIdentity } from '../../queries/appWorkloadIdentity'
import { useAppStartAfter } from '../../queries/appStartAfter'
import { webhookInboxQueryOptions } from '../../queries/webhookInbox'
import { appRolloutQueryOptions } from '../../queries/appRollout'
import { appScheduleQueryOptions } from '../../queries/appSchedule'
import { autoRollbackQueryOptions } from '../../queries/autoRollback'
import { autoRollbackSLOBurnQueryOptions } from '../../queries/autoRollbackSLOBurn'
import { badgeQueryOptions } from '../../queries/badge'
import { useBuildCacheSettings } from '../../queries/buildCache'
import { buildHooksQueryOptions } from '../../queries/buildHooks'
import { useAppBuildRunner } from '../../queries/buildRunners'
import { canaryQueryOptions } from '../../queries/canary'
import { ciTrustsQueryOptions } from '../../queries/ciDeploy'
import { deployFreezeQueryOptions } from '../../queries/deployFreeze'
import { cancelSupersededQueryOptions } from '../../queries/deployControl'
import { deploySafetyQueryOptions } from '../../queries/deployGate'
import { githubActionsQueryOptions } from '../../queries/githubActions'
import { imageAutoUpdateQueryOptions } from '../../queries/imageAutoUpdate'
import { useImageRetention } from '../../queries/imageRetention'
import { predeploySettingsQueryOptions } from '../../queries/predeploySnapshot'
import { previewStatusQueryOptions } from '../../queries/preview'
import { secretScanSettingsQueryOptions } from '../../queries/secretScan'
import { supplyChainSettingsQueryOptions } from '../../queries/supplyChain'
import type { AppDetail } from '../../types/appDetail'
import { formatPublishedPort } from '../../types/publishedPort'
import type { SettingValues } from '../../lib/settingCommands'
import type { Tone } from '../kit/tone'
import type { SettingValueChip } from '../settingsKit/SettingIndexRow'
import type { SettingsCardKey } from './groups'

export interface SettingSummary {
  value: SettingValueChip | null
  /** The setting is actively doing something, for the stage counts. */
  on: boolean
  values?: SettingValues
}

/** A missing key means the value is still loading. */
export type SettingSummaries = Partial<Record<SettingsCardKey, SettingSummary>>

// A duration with no non-zero digit turns its feature off.
function isZeroDuration(d: string): boolean {
  return !/[1-9]/.test(d)
}

export function useSettingSummaries(
  appName: string,
  app: AppDetail,
): SettingSummaries {
  const { t } = useTranslation('settingsKit')
  // A failed read (older server, no permission) says so instead of guessing.
  const quiet = { retry: false } as const

  const hooks = useQuery({ ...buildHooksQueryOptions(appName), ...quiet })
  const cache = useBuildCacheSettings()
  const runner = useAppBuildRunner(appName)
  const rollout = useQuery({ ...appRolloutQueryOptions(appName), ...quiet })
  const safety = useQuery({ ...deploySafetyQueryOptions(appName), ...quiet })
  const autoRollback = useQuery({
    ...autoRollbackQueryOptions(appName),
    ...quiet,
  })
  const snapshot = useQuery(predeploySettingsQueryOptions(appName))
  const slo = useQuery({
    ...autoRollbackSLOBurnQueryOptions(appName),
    ...quiet,
  })
  const canary = useQuery({ ...canaryQueryOptions(appName), ...quiet })
  const freeze = useQuery({ ...deployFreezeQueryOptions(appName), ...quiet })
  const supply = useQuery(supplyChainSettingsQueryOptions(appName))
  const secrets = useQuery(secretScanSettingsQueryOptions(appName))
  const retention = useImageRetention(appName)
  const expiry = useAppExpiry(appName)
  const restart = useAppRestartSchedule(appName)
  const startAfter = useAppStartAfter(appName)
  const devices = useAppDevices(appName)
  const inbox = useQuery({ ...webhookInboxQueryOptions(appName), ...quiet })
  const identity = useAppWorkloadIdentity(appName)
  const scheduled = useQuery(appScheduleQueryOptions(appName))
  const superseded = useQuery({
    ...cancelSupersededQueryOptions(appName),
    ...quiet,
  })
  const preview = useQuery(previewStatusQueryOptions(appName))
  const autoUpdate = useQuery({
    ...imageAutoUpdateQueryOptions(appName),
    ...quiet,
  })
  const badge = useQuery({ ...badgeQueryOptions(appName), ...quiet })
  const actions = useQuery({ ...githubActionsQueryOptions(appName), ...quiet })
  const trusts = useQuery({ ...ciTrustsQueryOptions(appName), ...quiet })

  function summary(
    tone: Tone,
    label: string,
    on: boolean,
    values?: SettingValues,
  ): SettingSummary {
    return { value: { tone, label }, on, values }
  }
  const off = (label = t('chips.off'), values?: SettingValues) =>
    summary('neutral', label, false, values)
  const toggle = (enabled: boolean, values?: SettingValues) =>
    enabled
      ? summary('success', t('chips.on'), true, { enabled, ...values })
      : off(t('chips.off'), { enabled, ...values })

  function read<T>(
    query: Pick<UseQueryResult<T>, 'data' | 'isError'>,
    map: (data: T) => SettingSummary,
  ): SettingSummary | undefined {
    if (query.data !== undefined) return map(query.data)
    return query.isError ? off(t('chips.unavailable')) : undefined
  }

  const strategyLabel = {
    rolling: t('chips.rolling'),
    recreate: t('chips.recreate'),
    'blue-green': t('chips.blueGreen'),
  }
  const lifecycleHooks = [app.hooks?.pre_deploy, app.hooks?.post_deploy].filter(
    Boolean,
  ).length
  const date = (iso: string) =>
    formatDate(iso, {
      month: 'short',
      day: 'numeric',
    })

  return {
    buildHooks: read(hooks, (list) =>
      list?.length
        ? summary('success', t('chips.hooks', { count: list.length }), true)
        : off(t('chips.none')),
    ),
    buildCache: read(cache, (list) => {
      const own = list?.find((s) => s.app_name === appName)
      return own?.enabled
        ? summary('success', t('chips.on'), true, {
            target: own.target_id,
            mode: own.mode,
          })
        : off()
    }),
    buildRunner: read(runner, (r) => {
      const mode = r.mode ?? 'auto'
      if (mode === 'auto')
        return summary('neutral', t('chips.auto'), false, { mode })
      return summary(
        'info',
        mode === 'node' ? t('chips.nodePinned') : t('chips.controlPlane'),
        true,
        { mode },
      )
    }),
    port:
      app.port > 0
        ? summary('info', t('chips.port', { port: app.port }), true, {
            port: app.port,
          })
        : summary('warning', t('chips.notSet'), false),
    startCommand:
      app.entrypoint?.length || app.command?.length
        ? summary('info', t('chips.custom'), true)
        : off(t('chips.default')),
    publishedPorts: app.published_ports?.length
      ? summary(
          'info',
          app.published_ports.map(formatPublishedPort).join(', '),
          true,
        )
      : off(t('chips.none')),
    dnsNames: app.dns_names?.length
      ? summary('info', app.dns_names.join(', '), true)
      : off(t('chips.none')),
    processUser:
      app.user || app.working_dir
        ? summary('info', app.user || app.working_dir || '', true, {
            user: app.user,
            workingDir: app.working_dir,
          })
        : off(t('chips.default')),
    registryLogin: app.registry_credential
      ? summary('info', app.registry_credential, true, {
          credential: app.registry_credential,
        })
      : off(t('chips.none')),
    strategy: summary(
      'accent',
      t('chips.replicas', {
        strategy: strategyLabel[app.strategy] ?? app.strategy,
        count: app.replicas,
      }),
      true,
      { strategy: app.strategy },
    ),
    rolloutPolicy: read(rollout, (r) =>
      Object.values(r?.policy ?? {}).some(Boolean)
        ? summary('success', t('chips.custom'), true)
        : off(t('chips.default')),
    ),
    hooks: lifecycleHooks
      ? summary('success', t('chips.hooks', { count: lifecycleHooks }), true)
      : off(t('chips.none')),
    safety: read(safety, ({ effective }) => {
      const values = {
        successThreshold: effective.success_threshold,
        stableWindow: effective.stable_window,
      }
      return isZeroDuration(effective.stable_window)
        ? summary('warning', t('chips.off'), false, values)
        : summary(
            'success',
            t('chips.stable', { window: effective.stable_window }),
            true,
            values,
          )
    }),
    watch: read(safety, ({ effective }) => {
      const mode = effective.watch_mode
      const values = { mode, window: effective.watch_window }
      if (mode === 'off')
        return summary('warning', t('chips.off'), false, values)
      return mode === 'auto'
        ? summary('success', t('chips.autoRollback'), true, values)
        : summary('info', t('chips.notify'), true, values)
    }),
    autoRollback: read(autoRollback, ({ enabled }) =>
      enabled
        ? toggle(true)
        : summary('warning', t('chips.off'), false, { enabled }),
    ),
    predeploySnapshot: read(snapshot, ({ mode }) =>
      mode === 'off'
        ? summary('warning', t('chips.off'), false, { mode: 'on' })
        : summary(
            'success',
            mode === 'require' ? t('chips.required') : t('chips.on'),
            true,
            { mode },
          ),
    ),
    sloBurn: read(slo, ({ mode }) => {
      if (mode === 'off') return off()
      const label = {
        auto: t('chips.autoRollback'),
        dry_run: t('chips.dryRun'),
        pause_for_human: t('chips.pause'),
      }[mode]
      return summary(mode === 'auto' ? 'success' : 'info', label, true, {
        mode,
      })
    }),
    canary: read(canary, (c) =>
      c.active
        ? summary('info', t('chips.canary', { weight: c.weight }), true, {
            image: c.image,
          })
        : off(t('chips.idle')),
    ),
    freeze: read(freeze, (f) => {
      if (f.status?.frozen) return summary('warning', t('chips.frozen'), true)
      const count = (f.windows?.length ?? 0) + (f.inherited?.length ?? 0)
      const first = f.windows?.[0]
      return count
        ? summary('success', t('chips.windows', { count }), true, {
            cron: first?.cron,
            duration: first?.duration,
          })
        : off(t('chips.none'))
    }),
    supplyChain: read(supply, (s) => {
      if (!s.server_enabled) return off(t('chips.serverOff'))
      if (!s.scan_enabled) return off()
      const gate = {
        off: t('chips.gateOff'),
        warn: t('chips.gateWarn'),
        block_on_critical: t('chips.gateCritical'),
        block_on_high: t('chips.gateHigh'),
      }[s.scan_gate]
      return summary('success', t('chips.scanOn', { gate }), true, {
        gate: s.scan_gate,
      })
    }),
    secretScan: read(secrets, ({ policy }) => {
      if (policy === 'off') return off()
      return policy === 'block'
        ? summary('success', t('chips.block'), true, { policy })
        : summary('info', t('chips.warn'), true, { policy })
    }),
    imageRetention: read(retention, (r) =>
      summary(
        r.source === 'app' ? 'info' : 'neutral',
        t('chips.keep', { count: r.effective_keep }),
        r.source === 'app',
        { keep: r.effective_keep },
      ),
    ),
    appExpiry: read(expiry, (e) => {
      if (e.state === 'none' || !e.expiry) return off(t('chips.never'))
      if (e.state === 'kept') return summary('success', t('chips.kept'), true)
      if (e.state === 'stopped')
        return summary('danger', t('chips.expired'), true)
      return summary(
        'warning',
        t('chips.expires', { date: date(e.expiry.expires_at) }),
        true,
      )
    }),
    webhookInbox: read(inbox, (list) =>
      list.some((h) => h.enabled)
        ? summary('info', list.map((h) => h.name).join(', '), true)
        : off(),
    ),
    devices: read(devices, (d) =>
      d.devices.length > 0
        ? summary('info', d.devices.map((e) => e.path).join(', '), true)
        : off(),
    ),
    identity: read(identity, (i) =>
      i.enabled
        ? summary('success', i.audiences.join(', '), true, {
            audience: i.audiences.join(','),
          })
        : off(),
    ),
    startAfter: read(startAfter, ({ start_after }) =>
      start_after.length > 0
        ? summary('info', start_after.map((e) => e.name).join(', '), true, {
            set: start_after.map((e) => e.ref).join(','),
          })
        : off(),
    ),
    restartSchedule: read(restart, ({ schedule }) =>
      schedule
        ? summary(
            schedule.last_status === 'failed' ? 'danger' : 'success',
            schedule.schedule,
            true,
            { schedule: schedule.schedule },
          )
        : off(),
    ),
    scheduled: read(scheduled, (s) =>
      s?.enabled
        ? summary('success', s.cron || t('chips.on'), true, {
            cron: s.cron,
            branch: s.branch,
          })
        : off(),
    ),
    cancelSuperseded: read(superseded, ({ enabled }) => toggle(enabled)),
    preview: read(preview, (p) => {
      if (!p.server_enabled) return off(t('chips.serverOff'))
      if (p.mode === 'off') return off()
      return summary(
        'success',
        p.mode === 'screenshot' ? t('chips.screenshot') : t('chips.metadata'),
        true,
        { mode: p.mode },
      )
    }),
    imageAutoUpdate: read(autoUpdate, ({ enabled }) => toggle(enabled)),
    badge: read(badge, ({ enabled }) => toggle(enabled)),
    githubActions: read(actions, (a) =>
      a.report_deployments || a.report_checks
        ? summary('success', t('chips.on'), true, {
            environment: a.environment,
          })
        : off(),
    ),
    ciDeploy: read(trusts, (list) =>
      list?.length
        ? summary('success', t('chips.trusts', { count: list.length }), true)
        : off(t('chips.none')),
    ),
    ciTemplates: { value: null, on: false },
  }
}

// ref: 17ac2cd0c263
