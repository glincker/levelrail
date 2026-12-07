import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import type { AppDetail, ServiceProbe } from '../../types/appDetail'
import { SettingIndexRow } from '../settingsKit/SettingIndexRow'
import { DetectProbe } from './DetectProbe'
import { FixButton } from '../settingsKit/FixButton'
import type { HealthActions } from './useHealthActions'

const KINDS = ['readiness', 'liveness', 'startup'] as const

/** Current probes as rows; the full editor lives in the sheet each row opens. */
export function HealthProbes({
  app,
  actions,
  onOpen,
}: Readonly<{ app: AppDetail; actions: HealthActions; onOpen: () => void }>) {
  const { t } = useTranslation('settingsKit')
  const preset = actions.catalog?.presets[0]
  const summary = (probe?: ServiceProbe | null) => {
    if (!probe) return t('healthPage.probes.off')
    if (probe.tcp) return t('healthPage.probes.tcp')
    if (probe.exec?.length) return t('healthPage.probes.exec')
    return probe.path
  }
  return (
    <section
      aria-labelledby="health-probes"
      className="overflow-hidden rounded-lg border border-border bg-card"
    >
      <h2 id="health-probes" className="px-3 pt-3 text-sm font-semibold">
        {t('healthPage.probes.title')}
      </h2>
      {app.health?.readiness ? null : (
        <div className="m-3 flex flex-wrap items-center gap-2 rounded-md border border-tone-warning-border bg-tone-warning-soft p-3">
          <p className="min-w-0 flex-1 basis-52 text-sm">
            {t('healthPage.probes.noReadiness')}
          </p>
          <DetectProbe app={app.name} actions={actions} />
          {preset ? (
            <FixButton
              label={t('healthPage.action.preset', { path: preset.path })}
              effect={t('healthPage.action.presetEffect', {
                path: preset.path,
              })}
              active
              onFix={() => actions.setReadinessPath(preset.path)}
            />
          ) : null}
        </div>
      )}
      <div className="divide-y divide-border">
        {KINDS.map((kind) => {
          const probe = app.health?.[kind]
          return (
            <SettingIndexRow
              key={kind}
              id={kind === 'readiness' ? 'healthProbe' : `healthProbe-${kind}`}
              title={t(`healthPage.probes.${kind}`)}
              description={t(`healthPage.probes.${kind}Desc`)}
              value={{
                label: summary(probe),
                tone: probe ? 'success' : 'neutral',
              }}
              onOpen={onOpen}
            />
          )
        })}
      </div>
      <div className="border-t border-border p-2">
        <Button type="button" size="sm" variant="ghost" onClick={onOpen}>
          {t('healthPage.action.editProbe')}
        </Button>
      </div>
    </section>
  )
}

// ref: 6fc32d3946ac
