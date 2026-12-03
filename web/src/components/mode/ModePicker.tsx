import { useState, type ComponentType } from 'react'
import { useTranslation } from 'react-i18next'
import {
  BoxesGlassIcon,
  ContainerGlassIcon,
  FileCodeGlassIcon,
  HouseGlassIcon,
  ServerGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useApplyMode } from '@/hooks/useApplyMode'
import { useIsRoot } from '@/hooks/useIsRoot'
import { UI_MODES, modeDiff, storedNavRaw, type UiMode } from '@/lib/uiMode'

type Icon = ComponentType<{ className?: string; 'aria-hidden'?: boolean }>

const ICONS: Record<UiMode, Icon> = {
  laptop: TerminalGlassIcon,
  homelab: HouseGlassIcon,
  'vps-single': ServerGlassIcon,
  'vps-multi': BoxesGlassIcon,
  'team-k8s': ContainerGlassIcon,
  iac: FileCodeGlassIcon,
}

/** ModePicker lists the modes, then a short diff of what the chosen one changes before applying it. */
export function ModePicker({
  current,
  detected,
  onDone,
}: {
  current: UiMode | null
  detected?: UiMode | null
  onDone: () => void
}) {
  const { t } = useTranslation('dashboard')
  const { t: tSteps } = useTranslation('getStarted')
  const isRoot = useIsRoot()
  const { apply, busy, sources } = useApplyMode(onDone)
  const [picked, setPicked] = useState<UiMode | null>(null)

  if (picked) {
    const diff = modeDiff(picked, storedNavRaw(), sources)
    const keys = Object.keys(diff.settings)
    return (
      <div className="space-y-2">
        <p className="text-sm font-medium text-foreground">
          {t(`mode.modes.${picked}.name`)}
        </p>
        <ul className="space-y-0.5 text-xs text-muted-foreground">
          <li>{t('mode.diff.pack', { pack: diff.pack })}</li>
          <li>
            {diff.hiddenGroups && diff.hiddenGroups.length > 0
              ? t('mode.diff.hide', { groups: diff.hiddenGroups.join(', ') })
              : t('mode.diff.navKept')}
          </li>
          <li>
            {t('mode.diff.checklist', {
              steps: diff.checklist
                .map((s) => tSteps(`steps.${s}.title`))
                .join(', '),
            })}
          </li>
          {keys.length > 0 ? (
            <li>{t('mode.diff.settings', { keys: keys.join(', ') })}</li>
          ) : null}
        </ul>
        <p className="text-xs text-muted-foreground">{t('mode.diff.safe')}</p>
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

  // Sized by the container: the same list sits in a narrow column and a wide settings page.
  return (
    <div className="@container">
      <ul className="grid grid-cols-1 gap-1.5 @lg:grid-cols-2">
        {UI_MODES.map((m) => {
          const Icon = ICONS[m]
          return (
            <li key={m} className="min-w-0">
              <button
                type="button"
                onClick={() => {
                  setPicked(m)
                }}
                aria-pressed={m === current}
                className={cn(
                  'flex h-full w-full items-start gap-2 rounded-lg border border-border bg-card px-3 py-2 text-left hover:bg-muted pointer-coarse:min-h-10',
                  (m === current || m === detected) &&
                    'border-primary bg-muted',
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
                  <span className="block text-xs text-muted-foreground">
                    {t(`mode.modes.${m}.hint`)}
                  </span>
                  {m === detected && m !== current ? (
                    <span className="block text-xs font-medium text-foreground">
                      {t('mode.detected.tag')}
                    </span>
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
