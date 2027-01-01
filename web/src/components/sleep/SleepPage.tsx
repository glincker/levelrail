import { lazy } from 'react'
import { useTranslation } from 'react-i18next'
import { useSettingPanel } from '../../hooks/useSettingPanel'
import { wakingScreenOf } from '../../lib/sleepState'
import { useAppSleep } from '../../queries/appSleep'
import { SettingIndexRow } from '../settingsKit/SettingIndexRow'
import { SettingSheet } from '../settingsKit/SettingSheet'
import { SleepHistoryCard } from '../SleepHistoryCard'
import { AppSleepHero } from './AppSleepHero'
import { SleepActivityStrip } from './SleepActivityStrip'
import { SleepIssues } from './SleepIssues'
import { WakeAheadCard } from './WakeAheadCard'

const AppSleepCard = lazy(() =>
  import('../AppSleepCard').then((m) => ({ default: m.AppSleepCard })),
)

export const SLEEP_PANEL = 'sleep'

/** State and savings first, then what blocks it, the settings and the history. */
export function SleepPage({ appName }: Readonly<{ appName: string }>) {
  const { t } = useTranslation('sleepHistory')
  const { t: td } = useTranslation('deploys')
  const { t: tk } = useTranslation('settingsKit')
  const { data: sleep } = useAppSleep(appName)
  const { panel, open, close } = useSettingPanel()
  const edit = () => open(SLEEP_PANEL)
  const idle = sleep.settings.idle_minutes
  const value = sleep.enabled
    ? {
        label: td('appSleep.presetMinutes', { count: idle }),
        tone: 'success' as const,
      }
    : { label: tk('chips.off'), tone: 'neutral' as const }
  const hold = sleep.settings.hold_requests
  const screen = wakingScreenOf(sleep)

  return (
    <div className="space-y-4">
      <AppSleepHero appName={appName} sleep={sleep} onSettings={edit} />
      <SleepIssues appName={appName} sleep={sleep} />
      <div className="divide-y divide-border overflow-hidden rounded-xl border border-border bg-card">
        <SettingIndexRow
          id={SLEEP_PANEL}
          title={td('appSleep.idleTitle')}
          description={t('page.idleHelp')}
          value={value}
          onOpen={edit}
        />
        <SettingIndexRow
          id="sleepWakingScreen"
          title={td('appSleep.screen.title')}
          description={td(`appSleep.screen.help.${screen}`)}
          value={{ label: td(`appSleep.screen.${screen}`), tone: 'neutral' }}
          onOpen={edit}
        />
        <SettingIndexRow
          id="sleepHold"
          title={td('appSleep.holdLabel')}
          description={td('appSleep.holdHelp')}
          value={{
            label: tk(hold ? 'chips.on' : 'chips.off'),
            tone: hold ? 'success' : 'neutral',
          }}
          onOpen={edit}
        />
      </div>
      {sleep.enabled && !sleep.sleeping ? (
        <section
          aria-label={t('page.activity')}
          className="space-y-2 rounded-xl border border-border bg-card p-4"
        >
          <h3 className="text-sm font-medium text-foreground">
            {t('page.activity')}
          </h3>
          <SleepActivityStrip activity={sleep.activity} />
        </section>
      ) : null}
      <SleepHistoryCard appName={appName} hideWhenOff />
      <WakeAheadCard appName={appName} />
      <SettingSheet
        open={panel === SLEEP_PANEL}
        onClose={close}
        settingId={SLEEP_PANEL}
        app={appName}
        title={tk('titles.sleep')}
        help={t('page.sheetHelp')}
        value={value}
        values={{ after: idle > 0 ? `${idle}m` : undefined }}
      >
        {panel === SLEEP_PANEL ? <AppSleepCard appName={appName} /> : null}
      </SettingSheet>
    </div>
  )
}

// ref: 06733c631f3f
