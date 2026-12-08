import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useSetAutoRollback } from '../../queries/autoRollback'
import { useDeploySafety, useSetDeploySafety } from '../../queries/deployGate'
import {
  usePredeploySettings,
  useSetPredeploySettings,
} from '../../queries/predeploySnapshot'
import { APP_SETTINGS } from '../../lib/appSettingsIndex'
import { TONE } from '../kit/tone'
import { FixButton } from '../settingsKit/FixButton'
import type { SettingSummaries } from './settingSummaries'
import type { SettingsCardKey } from './groups'

const RECOMMENDED = APP_SETTINGS.filter((e) => e.recommended).map((e) => e.id)

interface Fix {
  label: string
  effect: string
  run: () => Promise<unknown>
}

/** How many recommended safeguards are on, with a one click fix for the rest. */
export function SafetyPosture({
  appName,
  summaries,
  onOpen,
}: {
  appName: string
  summaries: SettingSummaries
  onOpen: (id: SettingsCardKey) => void
}) {
  const { t } = useTranslation(['settingsKit', 'deploySafety'])
  const safety = useDeploySafety(appName).data
  const snapshot = usePredeploySettings(appName).data
  const setSafety = useSetDeploySafety(appName)
  const setAutoRollback = useSetAutoRollback(appName)
  const setSnapshot = useSetPredeploySettings(appName)

  const port = summaries.port?.values?.port
  const known = RECOMMENDED.every((id) => summaries[id])
  const onCount = RECOMMENDED.filter((id) => summaries[id]?.on).length
  const allOn = known && onCount === RECOMMENDED.length
  const tone = TONE[!known ? 'neutral' : allOn ? 'success' : 'warning']

  function fixFor(id: SettingsCardKey): Fix | null {
    if (id === 'safety' && safety) {
      // Only offered when the platform default itself has a window.
      if (!/[1-9]/.test(safety.defaults.stable_window)) return null
      return {
        label: t('settingsKit:posture.turnOnSafety'),
        effect: t('settingsKit:posture.effectSafety'),
        run: () =>
          setSafety.mutateAsync({
            ...safety.overrides,
            stable_window: null,
            success_threshold: null,
          }),
      }
    }
    if (id === 'watch' && safety) {
      const mode =
        safety.defaults.watch_mode === 'off'
          ? 'auto'
          : safety.defaults.watch_mode
      return {
        label: t('settingsKit:posture.turnOnWatch'),
        effect: t('settingsKit:posture.effectWatch', {
          mode: t(`deploySafety:autoRollback.mode.${mode}`),
        }),
        run: () =>
          setSafety.mutateAsync({
            ...safety.overrides,
            watch_mode: mode,
            auto_rollback: null,
          }),
      }
    }
    if (id === 'autoRollback') {
      return {
        label: t('settingsKit:posture.turnOnAutoRollback'),
        effect: t('settingsKit:posture.effectAutoRollback'),
        run: () => setAutoRollback.mutateAsync(true),
      }
    }
    if (id === 'predeploySnapshot' && snapshot) {
      return {
        label: t('settingsKit:posture.turnOnSnapshot'),
        effect: t('settingsKit:posture.effectSnapshot'),
        run: () =>
          setSnapshot.mutateAsync({
            mode: 'on',
            target_id: snapshot.target_id,
          }),
      }
    }
    return null
  }

  return (
    <section
      aria-labelledby="safety-posture-title"
      className={cn('space-y-3 rounded-lg border p-3', tone.border, tone.soft)}
    >
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <h2
          id="safety-posture-title"
          className="text-sm font-semibold text-foreground"
        >
          {t('settingsKit:posture.title')}
        </h2>
        <p role="status" className={cn('text-sm font-medium', tone.text)}>
          {!known
            ? t('settingsKit:posture.loading')
            : allOn
              ? t('settingsKit:posture.allOn')
              : t('settingsKit:posture.score', {
                  on: onCount,
                  total: RECOMMENDED.length,
                })}
        </p>
        <span aria-hidden="true" className="flex w-40 gap-1">
          {RECOMMENDED.map((id, i) => (
            <span
              key={id}
              className={cn(
                'h-1.5 flex-1 rounded-full',
                i < onCount
                  ? 'bg-tone-success-solid'
                  : 'bg-muted-foreground/30',
              )}
            />
          ))}
        </span>
      </div>
      <ul className="flex flex-wrap gap-2">
        {RECOMMENDED.map((id) => {
          const state = summaries[id]
          const name = t(`settingsKit:titles.${id}`)
          const label = state?.value?.label ?? '...'
          const dot =
            TONE[state?.on ? 'success' : (state?.value?.tone ?? 'neutral')]
          // Only a known "off" is warning toned; an unreadable value is neutral.
          const fix = state?.value?.tone === 'warning' ? fixFor(id) : null
          return (
            <li
              key={id}
              className="flex flex-wrap items-center gap-2 rounded-md border border-border bg-card py-1 pr-1 pl-2"
            >
              <button
                type="button"
                aria-label={t('settingsKit:posture.openName', {
                  name,
                  state: label,
                })}
                onClick={() => {
                  onOpen(id)
                }}
                className="flex min-h-8 items-center gap-1.5 rounded text-xs focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
              >
                <span
                  aria-hidden="true"
                  className={cn('size-2 rounded-full', dot.solid)}
                />
                <span className="font-medium text-foreground">{name}</span>
                <span className="text-muted-foreground">
                  {/* "Port Port 80" reads twice, keep the number only. */}
                  {id === 'port' && state?.on ? port : label}
                </span>
              </button>
              {fix ? (
                <FixButton
                  label={fix.label}
                  effect={fix.effect}
                  active
                  onFix={fix.run}
                />
              ) : null}
              {id === 'port' && state && !state.on ? (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    onOpen(id)
                  }}
                >
                  {t('settingsKit:posture.setPort')}
                </Button>
              ) : null}
            </li>
          )
        })}
      </ul>
    </section>
  )
}

// ref: 781bd63c7691
