import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useApplyMode } from '@/hooks/useApplyMode'
import { useAutoMode } from '@/hooks/useAutoMode'
import { useIsRoot } from '@/hooks/useIsRoot'
import { useUiMode } from '@/hooks/useUiMode'
import {
  UI_MODE_AUTO_STORAGE_KEY,
  UI_MODE_AUTO_UNDONE_STORAGE_KEY,
  modeCardView,
} from '@/lib/modeDetect'
import { UI_MODE_DISMISSED_STORAGE_KEY } from '@/lib/uiMode'
import { MODES, type UsageMode } from '@/lib/usage/modes'
import { cn } from '@/lib/utils'
import { useStoredRaw, writeRaw } from '@/lib/usage/localStore'
import { modeSuggestionQueryOptions } from '@/queries/modeSuggestion'
import { serverUiModeQueryOptions } from '@/queries/uiModeSync'
import { ModePicker } from './ModePicker'

/** One line of the four modes; a pick asks for its scope inline before applying. */
function CompactModes({
  detected,
  busy,
  onApply,
  onSkip,
}: {
  detected: UsageMode | null
  busy: boolean
  onApply: (mode: UsageMode, everyone: boolean) => void
  onSkip: () => void
}) {
  const { t } = useTranslation('dashboard')
  const [picked, setPicked] = useState<UsageMode | null>(null)
  return (
    <section
      aria-label={t('mode.title')}
      className="flex flex-wrap items-center gap-x-3 gap-y-1.5 rounded-lg border border-border bg-card px-3 py-1.5"
    >
      <h2 className="text-sm font-semibold text-foreground">
        {t('mode.title')}
      </h2>
      {picked ? (
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="text-sm font-medium text-foreground">
            {t(`mode.modes.${picked}.name`)}
          </span>
          <Button
            size="sm"
            disabled={busy}
            onClick={() => {
              onApply(picked, true)
            }}
          >
            {t('mode.applyAll')}
          </Button>
          <Button
            size="sm"
            variant="outline"
            disabled={busy}
            onClick={() => {
              onApply(picked, false)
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
      ) : (
        <div
          role="group"
          aria-label={t('mode.title')}
          className="inline-flex flex-wrap rounded-lg border border-border p-0.5"
        >
          {MODES.map((m) => (
            <button
              key={m}
              type="button"
              aria-pressed={m === detected}
              title={t(`mode.modes.${m}.hint`)}
              onClick={() => {
                setPicked(m)
              }}
              className={cn(
                'rounded-md px-2.5 py-1 text-xs font-medium text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/60 focus-visible:outline-none pointer-coarse:min-h-10',
                m === detected && 'bg-muted text-foreground',
              )}
            >
              {t(`mode.modes.${m}.name`)}
            </button>
          ))}
        </div>
      )}
      <button
        type="button"
        aria-label={t('mode.skip')}
        onClick={onSkip}
        className="ml-auto rounded-full p-1 text-muted-foreground hover:bg-muted hover:text-foreground"
      >
        <XGlassIcon aria-hidden className="size-4.5" />
      </button>
    </section>
  )
}

/** ModeCard offers the detected mode, or asks root where Levelrail runs; skipping or choosing hides it. */
export function ModeCard({ compact = false }: { compact?: boolean }) {
  const { t } = useTranslation('dashboard')
  const isRoot = useIsRoot()
  const { mode, dismissed, loaded } = useUiMode()
  const server = useQuery(serverUiModeQueryOptions()).data
  const auto = useStoredRaw(UI_MODE_AUTO_STORAGE_KEY) !== null
  const undone = useStoredRaw(UI_MODE_AUTO_UNDONE_STORAGE_KEY) === '1'
  const wanted = isRoot && loaded && !dismissed && (mode === null || auto)
  const suggestion = useQuery(modeSuggestionQueryOptions(wanted))
  const [choosing, setChoosing] = useState(false)
  const done = () => {
    writeRaw(UI_MODE_DISMISSED_STORAGE_KEY, '1')
  }
  const { apply, busy } = useApplyMode(done)
  const automatic = useAutoMode()
  const found = suggestion.data?.mode ?? null
  const view = modeCardView({
    mode,
    dismissed,
    auto,
    undone,
    serverUnset: server?.available === true && server.mode === null,
    suggestion: suggestion.data,
  })

  const autoMode = wanted && view === 'apply-auto' ? found : null
  const applyAuto = automatic.apply
  useEffect(() => {
    if (autoMode) void applyAuto(autoMode)
    // applyAuto changes identity every render; the mode is the only trigger.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [autoMode])

  if (!wanted || view === 'hidden' || view === 'apply-auto') return null
  if (suggestion.isLoading) return null

  const showsPicker = !(
    view === 'applied' ||
    (view === 'detected' && found && !choosing)
  )
  if (compact && showsPicker) {
    return (
      <CompactModes
        detected={found}
        busy={busy}
        onApply={(m, everyone) => {
          void apply(m, everyone)
        }}
        onSkip={done}
      />
    )
  }

  const name = found ? t(`mode.modes.${found}.name`) : ''
  const reason = suggestion.data
    ? t(`mode.reason.${suggestion.data.reasonCode}`, {
        defaultValue: suggestion.data.reason,
      })
    : ''

  return (
    <section
      aria-label={t('mode.title')}
      className="space-y-2 rounded-lg border border-border bg-card p-3"
    >
      <div className="flex items-start gap-2">
        <h2 className="min-w-0 flex-1 text-sm font-semibold break-words text-foreground">
          {t('mode.title')}
        </h2>
        <button
          type="button"
          aria-label={t('mode.skip')}
          onClick={() => {
            if (view === 'applied') automatic.keep()
            else done()
          }}
          className="rounded-full p-1 text-muted-foreground hover:bg-muted hover:text-foreground"
        >
          <XGlassIcon aria-hidden className="size-4.5" />
        </button>
      </div>
      {view === 'applied' && auto ? (
        <div className="space-y-2">
          <p className="text-sm break-words text-foreground">
            {t('mode.detected.applied', {
              mode: t('mode.modes.computer.name'),
            })}
          </p>
          <p className="text-xs text-muted-foreground">{reason}</p>
          <div className="flex flex-wrap gap-2">
            <Button size="sm" onClick={automatic.keep}>
              {t('mode.detected.keep')}
            </Button>
            <Button
              size="sm"
              variant="outline"
              onClick={() => {
                void automatic.undo()
              }}
            >
              {t('mode.detected.undo')}
            </Button>
          </div>
        </div>
      ) : view === 'detected' && found && !choosing ? (
        <div className="space-y-2">
          <p className="text-sm font-medium break-words text-foreground">
            {t('mode.detected.title', { mode: name })}
          </p>
          <p className="text-xs text-muted-foreground">{reason}</p>
          <div className="flex flex-wrap gap-2">
            <Button
              size="sm"
              disabled={busy}
              className="h-auto min-h-8 whitespace-normal"
              onClick={() => {
                void apply(found, true)
              }}
            >
              {t('mode.detected.use', { mode: name })}
            </Button>
            <Button
              size="sm"
              variant="ghost"
              disabled={busy}
              onClick={() => {
                setChoosing(true)
              }}
            >
              {t('mode.detected.other')}
            </Button>
          </div>
        </div>
      ) : (
        <ModePicker current={null} detected={found} onDone={done} />
      )}
    </section>
  )
}
