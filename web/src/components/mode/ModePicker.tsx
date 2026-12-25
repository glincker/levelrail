import { useState, type ComponentType } from 'react'
import { useTranslation } from 'react-i18next'
import {
  BoxesGlassIcon,
  HouseGlassIcon,
  ServerGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useApplyMode } from '@/hooks/useApplyMode'
import { useIsRoot } from '@/hooks/useIsRoot'
import { settingsToApply } from '@/lib/uiMode'
import { MODES, type UsageMode } from '@/lib/usage/modes'

type Icon = ComponentType<{ className?: string; 'aria-hidden'?: boolean }>

const ICONS: Record<UsageMode, Icon> = {
  server: ServerGlassIcon,
  home: HouseGlassIcon,
  hybrid: BoxesGlassIcon,
  computer: TerminalGlassIcon,
}

/** ModeChoices is the list of the four modes, shared with onboarding. */
export function ModeChoices({
  current,
  detected,
  onPick,
}: {
  current: UsageMode | null
  detected?: UsageMode | null
  onPick: (mode: UsageMode) => void
}) {
  const { t } = useTranslation('dashboard')
  // Sized by the container: the same list sits in a narrow column and a wide settings page.
  return (
    <div className="@container">
      <ul className="grid grid-cols-1 gap-1.5 @lg:grid-cols-2">
        {MODES.map((m) => {
          const Icon = ICONS[m]
          return (
            <li key={m} className="min-w-0">
              <button
                type="button"
                onClick={() => {
                  onPick(m)
                }}
                aria-pressed={m === current}
                className={cn(
                  'flex h-full w-full items-start gap-2 rounded-lg border border-transparent bg-foreground/5 px-3 py-2 text-left hover:bg-foreground/10 pointer-coarse:min-h-10',
                  m === current && 'border-state-accent bg-state-selected',
                )}
              >
                <Icon
                  aria-hidden
                  className="mt-0.5 size-5 shrink-0 text-muted-foreground"
                />
                <span className="min-w-0 break-words hyphens-auto">
                  <span className="block text-sm font-medium text-foreground">
                    {t(`mode.modes.${m}.name`)}
                  </span>
                  <span className="block text-sm text-muted-foreground">
                    {t(`mode.modes.${m}.hint`)}
                  </span>
                  {m === detected && m !== current ? (
                    <Badge variant="accent" className="mt-1">
                      {t('mode.detected.tag')}
                    </Badge>
                  ) : null}
                </span>
              </button>
            </li>
          )
        })}
      </ul>
    </div>
  )
}

/** ModePicker lists the modes, then what the chosen one changes before applying it. */
export function ModePicker({
  current,
  detected,
  onDone,
}: {
  current: UsageMode | null
  detected?: UsageMode | null
  onDone: () => void
}) {
  const { t } = useTranslation('dashboard')
  const isRoot = useIsRoot()
  const { apply, busy, sources } = useApplyMode(onDone)
  const [picked, setPicked] = useState<UsageMode | null>(null)

  if (picked) {
    const keys = Object.keys(settingsToApply(picked, sources))
    return (
      <div className="space-y-2">
        <p className="text-sm font-medium text-foreground">
          {t(`mode.modes.${picked}.name`)}
        </p>
        <ul className="space-y-0.5 text-sm text-muted-foreground">
          <li>{t('mode.diff.reorder')}</li>
          {isRoot && keys.length > 0 ? (
            <li>{t('mode.diff.settings', { keys: keys.join(', ') })}</li>
          ) : null}
        </ul>
        <p className="text-sm text-muted-foreground">{t('mode.diff.safe')}</p>
        <div className="flex flex-wrap gap-2">
          {isRoot ? (
            <Button
              size="sm"
              disabled={busy}
              onClick={() => {
                void apply(picked, true)
              }}
            >
              {t('mode.applyAll')}
            </Button>
          ) : null}
          <Button
            size="sm"
            variant={isRoot ? 'outline' : 'default'}
            disabled={busy}
            onClick={() => {
              void apply(picked, false)
            }}
          >
            {t('mode.applyMe')}
          </Button>
          <Button
            size="sm"
            variant="ghost"
            disabled={busy}
            onClick={() => {
              setPicked(null)
            }}
          >
            {t('mode.back')}
          </Button>
        </div>
      </div>
    )
  }

  return (
    <ModeChoices current={current} detected={detected} onPick={setPicked} />
  )
}
