import { lazy } from 'react'
import { useTranslation } from 'react-i18next'
import { Skeleton } from '@/components/ui/skeleton'
import { useSettingPanel } from '../../hooks/useSettingPanel'
import type { AppDetail } from '../../types/appDetail'
import { AppUptimeReport } from '../apps/AppUptimeReport'
import { SettingSheet } from '../settingsKit/SettingSheet'
import { AppLoadCheckCard } from './AppLoadCheckCard'
import { HealthCharts } from './HealthCharts'
import { HealthChecks } from './HealthChecks'
import { HealthProbes } from './HealthProbes'
import { HealthProblems } from './HealthProblems'
import { HealthVerdictCard } from './HealthVerdictCard'
import { ProbeStrip } from './ProbeStrip'
import { RestartHistory } from './RestartHistory'
import { SelfHealCard } from './SelfHealCard'
import { useHealthActions } from './useHealthActions'
import { useHealthVerdict } from './useHealthVerdict'
import { VerdictAction, VerdictCommand } from './VerdictAction'

const HealthCheckEditor = lazy(() =>
  import('../HealthCheckEditor').then((m) => ({
    default: m.HealthCheckEditor,
  })),
)

export const HEALTH_PANEL = 'healthProbe'

/** Verdict first, then what is wrong with its fix, then the evidence. */
export function HealthPage({ app }: Readonly<{ app: AppDetail }>) {
  const { t } = useTranslation('settingsKit')
  const { t: tp } = useTranslation('appPages')
  const health = useHealthVerdict(app.name)
  const actions = useHealthActions(app, health.explain)
  const { panel, open, close } = useSettingPanel()
  const edit = () => open(HEALTH_PANEL)
  const asleepSince = health.sleep?.sleeping ? health.sleep.since : undefined

  return (
    <div className="space-y-4">
      {health.loading ? (
        <Skeleton className="h-28 rounded-xl" />
      ) : (
        <HealthVerdictCard
          verdict={health.verdict}
          action={
            <VerdictAction
              app={app.name}
              verdict={health.verdict}
              explain={health.explain}
              actions={actions}
            />
          }
          footer={
            health.verdict.state === 'failing' ||
            health.verdict.state === 'degraded' ? (
              <VerdictCommand explain={health.explain} />
            ) : null
          }
        />
      )}
      {health.loading ? null : (
        <HealthProblems
          app={app}
          verdict={health.verdict}
          explain={health.explain}
          status={health.status}
          restartTimes={health.restartTimes}
          score={health.score}
          conditions={health.conditions}
          actions={actions}
          onEditProbe={edit}
        />
      )}
      <SelfHealCard app={app.name} />
      <ProbeStrip app={app.name} />
      <RestartHistory app={app.name} />
      <HealthCharts app={app.name} asleepSince={asleepSince}>
        <HealthProbes app={app} actions={actions} onOpen={edit} />
      </HealthCharts>
      <HealthChecks app={app.name} score={health.score} />
      <AppLoadCheckCard
        key={app.name}
        appName={app.name}
        domains={app.domains ?? []}
      />
      <AppUptimeReport app={app.name} />
      <SettingSheet
        open={panel === HEALTH_PANEL}
        onClose={close}
        settingId={HEALTH_PANEL}
        app={app.name}
        title={t('healthPage.probes.sheetTitle')}
        help={tp('health.probesTip')}
        values={{ path: app.health?.readiness?.path }}
        wide
      >
        {panel === HEALTH_PANEL ? <HealthCheckEditor app={app} /> : null}
      </SettingSheet>
    </div>
  )
}

// ref: b83509349d08
