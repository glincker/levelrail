import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CatchBoundary } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useSettingPanel } from '../../hooks/useSettingPanel'
import {
  APP_SETTINGS,
  isAppSettingId,
  type AppSettingEntry,
} from '../../lib/appSettingsIndex'
import type { AppDetail } from '../../types/appDetail'
import { TONE } from '../kit/tone'
import { InPageSearch } from '../settingsKit/InPageSearch'
import { SettingIndexRow } from '../settingsKit/SettingIndexRow'
import { SettingSheet } from '../settingsKit/SettingSheet'
import { SafetyPosture } from './SafetyPosture'
import { StagePipeline } from './StagePipeline'
import { SETTING_CARDS, WIDE_SETTINGS } from './settingCards'
import { SETTING_ICONS } from './settingIcons'
import { useSettingSummaries } from './settingSummaries'
import {
  SETTINGS_GROUP_IDS,
  type SettingsCardKey,
  type SettingsGroupId,
} from './groups'

// These cards fall back to a server default when a field is left empty.
const DEFAULTS_HINT: ReadonlySet<SettingsCardKey> = new Set([
  'port',
  'safety',
  'watch',
])

export function DeploySettingsIndex({ app }: { app: AppDetail }) {
  const { t } = useTranslation(['settingsKit', 'common'])
  const { panel, open, close } = useSettingPanel()
  const summaries = useSettingSummaries(app.name, app)
  const [stage, setStage] = useState<SettingsGroupId | null>(null)

  const active = panel && isAppSettingId(panel) ? panel : undefined
  // Kept after close so the sheet does not empty while it slides out.
  const [shown, setShown] = useState(active)
  if (active && active !== shown) setShown(active)

  const title = (id: SettingsCardKey) => t(`settingsKit:titles.${id}`)
  const describe = (id: SettingsCardKey) =>
    t(`common:deploySettings.cards.${id}`)

  const row = (entry: AppSettingEntry) => {
    const summary = summaries[entry.id]
    const Icon = SETTING_ICONS[entry.id]
    const tone = TONE[summary?.value?.tone ?? 'neutral']
    return (
      <li
        key={entry.id}
        className="overflow-hidden rounded-lg border border-border bg-card"
      >
        <SettingIndexRow
          id={entry.id}
          title={title(entry.id)}
          description={describe(entry.id)}
          value={summary?.value}
          recommended={entry.recommended}
          icon={
            <span
              className={cn(
                'grid size-8 place-items-center rounded-md border',
                tone.soft,
                tone.border,
                tone.text,
              )}
            >
              <Icon className="size-4.5" />
            </span>
          }
          onOpen={() => {
            open(entry.id)
          }}
        />
      </li>
    )
  }

  const Card = shown ? SETTING_CARDS[shown] : null

  return (
    <div className="@container space-y-4">
      <StagePipeline summaries={summaries} active={stage} onSelect={setStage} />
      <SafetyPosture appName={app.name} summaries={summaries} onOpen={open} />
      <InPageSearch
        label={t('settingsKit:search.deployLabel')}
        items={APP_SETTINGS.map((e) => ({
          id: e.id,
          title: title(e.id),
          description: describe(e.id),
          keywords: e.keywords,
        }))}
        onOpen={(id) => {
          open(id)
        }}
      />
      {stage ? (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          onClick={() => {
            setStage(null)
          }}
        >
          {t('settingsKit:pipeline.showAll')}
        </Button>
      ) : null}
      {SETTINGS_GROUP_IDS.filter((id) => !stage || id === stage).map((id) => (
        <section
          key={id}
          id={id}
          aria-labelledby={`settings-group-${id}`}
          className="space-y-2"
        >
          <div className="flex flex-wrap items-baseline gap-x-2">
            <h2
              id={`settings-group-${id}`}
              className="text-sm font-semibold text-foreground"
            >
              {t(`common:deploySettings.groups.${id}.title`)}
            </h2>
            <p className="text-xs text-muted-foreground">
              {t(`common:deploySettings.groups.${id}.description`)}
            </p>
          </div>
          <ul className="grid grid-cols-1 gap-2 @3xl:grid-cols-2">
            {APP_SETTINGS.filter((e) => e.stage === id).map(row)}
          </ul>
        </section>
      ))}
      {shown && Card ? (
        <SettingSheet
          open={active !== undefined}
          onClose={close}
          settingId={shown}
          app={app.name}
          title={title(shown)}
          help={
            DEFAULTS_HINT.has(shown)
              ? `${describe(shown)} ${t('common:deploySettings.recommended')}`
              : describe(shown)
          }
          value={summaries[shown]?.value}
          values={summaries[shown]?.values}
          wide={WIDE_SETTINGS.has(shown)}
        >
          {/* A card that fails to load must not take the whole page down. */}
          <CatchBoundary
            getResetKey={() => shown}
            errorComponent={({ error }) => (
              <p role="alert" className="text-sm text-destructive">
                {error instanceof Error ? error.message : String(error)}
              </p>
            )}
          >
            <Card app={app} />
          </CatchBoundary>
        </SettingSheet>
      ) : null}
    </div>
  )
}

// ref: c9a0bafecd9c
