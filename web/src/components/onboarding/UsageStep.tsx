import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  BoxesGlassIcon,
  CircleCheckGlassIcon,
  HouseGlassIcon,
  ServerGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { LiftCheck } from '@/components/ui/lift-check'
import { cn } from '@/lib/utils'
import { useApplyMode } from '@/hooks/useApplyMode'
import { useIsRoot } from '@/hooks/useIsRoot'
import { useUiMode } from '@/hooks/useUiMode'
import { settingsToApply } from '@/lib/uiMode'
import { MODES, type UsageMode } from '@/lib/usage/modes'
import { modeSuggestionQueryOptions } from '@/queries/modeSuggestion'
import { rise } from './rise'

const ICONS = {
  server: ServerGlassIcon,
  home: HouseGlassIcon,
  hybrid: BoxesGlassIcon,
  computer: TerminalGlassIcon,
} as const

/** UsageStep asks how Levelrail is used and says what the answer changes; Continue without applying keeps Everything. */
export default function UsageStep() {
  const { t } = useTranslation('dashboard')
  const { mode } = useUiMode()
  const root = useIsRoot()
  const detected = useQuery(modeSuggestionQueryOptions(root)).data?.mode
  const { apply, busy, sources } = useApplyMode(() => undefined)
  const [picked, setPicked] = useState<UsageMode | null>(null)
  const chosen = picked ?? mode ?? detected ?? 'hybrid'
  const keys = Object.keys(settingsToApply(chosen, sources))
  const effects = [
    t('mode.diff.reorder'),
    ...(root && keys.length > 0
      ? [t('mode.diff.settings', { keys: keys.join(', ') })]
      : []),
    t('mode.diff.safe'),
  ]
  return (
    <div className="space-y-4">
      <fieldset disabled={busy} className="border-0 p-0">
        <legend className="sr-only">{t('mode.title')}</legend>
        <div className="grid gap-3 sm:grid-cols-2">
          {MODES.map((m, i) => {
            const Icon = ICONS[m]
            return (
              <label
                key={m}
                data-selected={m === chosen}
                className={cn(
                  'glinr-lift flex cursor-pointer items-start gap-3 p-4 pr-9 has-focus-visible:ring-3 has-focus-visible:ring-ring/50',
                  rise(i),
                )}
              >
                <input
                  type="radio"
                  name="onboarding-usage"
                  className="sr-only"
                  checked={m === chosen}
                  onChange={() => setPicked(m)}
                />
                {m === chosen ? <LiftCheck /> : null}
                <Icon
                  aria-hidden="true"
                  className="size-8 shrink-0 text-brand"
                />
                <span className="min-w-0">
                  <span className="flex flex-wrap items-center gap-2 text-base font-semibold">
                    {t(`mode.modes.${m}.name`)}
                    {m === detected ? (
                      <Badge variant="accent">{t('mode.detected.tag')}</Badge>
                    ) : null}
                  </span>
                  <span className="block text-sm text-muted-foreground">
                    {t(`mode.modes.${m}.hint`)}
                  </span>
                </span>
              </label>
            )
          })}
        </div>
      </fieldset>
      <div className="space-y-3 rounded-2xl bg-foreground/4 p-4">
        <ul aria-live="polite" className="space-y-2 text-sm">
          {effects.map((line) => (
            <li key={line} className="flex items-start gap-2">
              <CircleCheckGlassIcon
                aria-hidden="true"
                className="size-5 shrink-0 text-tone-success"
              />
              <span className="min-w-0 wrap-anywhere">{line}</span>
            </li>
          ))}
        </ul>
        <div className="flex flex-wrap gap-2">
          {root ? (
            <Button
              type="button"
              size="sm"
              disabled={busy}
              onClick={() => void apply(chosen, true)}
            >
              {t('mode.applyAll')}
            </Button>
          ) : null}
          <Button
            type="button"
            size="sm"
            variant={root ? 'outline' : 'default'}
            disabled={busy}
            onClick={() => void apply(chosen, false)}
          >
            {t('mode.applyMe')}
          </Button>
        </div>
      </div>
    </div>
  )
}

// ref: 3c033861ec0b
