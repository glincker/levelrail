import { useTranslation } from 'react-i18next'
import {
  BoxGlassIcon,
  RocketGlassIcon,
  ShieldCheckGlassIcon,
  WorkflowGlassIcon,
} from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { APP_SETTINGS } from '../../lib/appSettingsIndex'
import type { SettingSummaries } from './settingSummaries'
import { SETTINGS_GROUP_IDS, type SettingsGroupId } from './groups'

const STAGE_ICONS = {
  build: BoxGlassIcon,
  run: RocketGlassIcon,
  safety: ShieldCheckGlassIcon,
  automation: WorkflowGlassIcon,
} as const

/** The pipeline is the page navigation: each stage filters the list. */
export function StagePipeline({
  summaries,
  active,
  onSelect,
}: {
  summaries: SettingSummaries
  active: SettingsGroupId | null
  onSelect: (stage: SettingsGroupId | null) => void
}) {
  const { t } = useTranslation(['settingsKit', 'common'])
  return (
    <nav aria-label={t('settingsKit:pipeline.label')}>
      <ol className="grid grid-cols-2 gap-2 @lg:grid-cols-4">
        {SETTINGS_GROUP_IDS.map((stage, i) => {
          const entries = APP_SETTINGS.filter((e) => e.stage === stage)
          const on = entries.filter((e) => summaries[e.id]?.on).length
          const Icon = STAGE_ICONS[stage]
          const selected = active === stage
          return (
            <li key={stage}>
              <button
                type="button"
                aria-pressed={selected}
                onClick={() => {
                  onSelect(selected ? null : stage)
                }}
                className={cn(
                  'flex h-full min-h-11 w-full flex-col gap-2 rounded-lg border bg-card p-3 text-left transition-colors hover:bg-muted/60 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none motion-reduce:transition-none',
                  selected
                    ? 'border-state-accent bg-state-selected'
                    : 'border-border',
                )}
              >
                <span className="flex items-center gap-2">
                  <span
                    aria-hidden="true"
                    className={cn(
                      'size-1.5 shrink-0 rounded-full bg-state-accent',
                      !selected && 'invisible',
                    )}
                  />
                  <Icon aria-hidden="true" className="size-5 shrink-0" />
                  <span className="text-sm font-semibold text-foreground">
                    {i + 1}. {t(`common:deploySettings.groups.${stage}.title`)}
                  </span>
                </span>
                <span className="text-xs text-muted-foreground">
                  {t('settingsKit:pipeline.onOf', {
                    on,
                    total: entries.length,
                  })}
                </span>
                <span aria-hidden="true" className="flex gap-0.5">
                  {entries.map((e, n) => (
                    <span
                      key={e.id}
                      className={cn(
                        'h-1 flex-1 rounded-full',
                        n < on ? 'bg-tone-success-solid' : 'bg-muted',
                      )}
                    />
                  ))}
                </span>
              </button>
            </li>
          )
        })}
      </ol>
    </nav>
  )
}

// ref: 6579bda4266d
