import { useEffect, useState, useSyncExternalStore } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useApplyMode } from '@/hooks/useApplyMode'
import { useAutoMode } from '@/hooks/useAutoMode'
import { useIsRoot } from '@/hooks/useIsRoot'
import { setLocalMode, subscribeLocalMode, useUiMode } from '@/hooks/useUiMode'
import {
  UI_MODE_AUTO_STORAGE_KEY,
  UI_MODE_AUTO_UNDONE_STORAGE_KEY,
  modeCardView,
  parseAutoApplied,
} from '@/lib/modeDetect'
import { UI_MODE_DISMISSED_STORAGE_KEY, readLocal } from '@/lib/uiMode'
import { modeSuggestionQueryOptions } from '@/queries/modeSuggestion'
import { serverUiModeQueryOptions } from '@/queries/uiModeSync'
import { ModePicker } from './ModePicker'

function useStored(key: string): string | null {
  const read = () => readLocal(key)
  return useSyncExternalStore(subscribeLocalMode, read, read)
}

/** ModeCard offers the detected mode, or asks root where Levelrail runs; skipping or choosing hides it. */
export function ModeCard() {
  const { t } = useTranslation('dashboard')
  const isRoot = useIsRoot()
  const { mode, dismissed, loaded } = useUiMode()
  const server = useQuery(serverUiModeQueryOptions()).data
  const auto = parseAutoApplied(useStored(UI_MODE_AUTO_STORAGE_KEY))
  const undone = useStored(UI_MODE_AUTO_UNDONE_STORAGE_KEY) === '1'
  const wanted = isRoot && loaded && !dismissed && (mode === null || !!auto)
  const suggestion = useQuery(modeSuggestionQueryOptions(wanted))
  const [choosing, setChoosing] = useState(false)
  const done = () => {
    setLocalMode(UI_MODE_DISMISSED_STORAGE_KEY, '1')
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
            {t('mode.detected.applied', { mode: t('mode.modes.laptop.name') })}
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
                void automatic.undo(auto)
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
