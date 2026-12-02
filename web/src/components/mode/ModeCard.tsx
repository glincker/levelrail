import { useTranslation } from 'react-i18next'
import { XGlassIcon } from '@thesvg/ui-react'
import { useIsRoot } from '@/hooks/useIsRoot'
import { setLocalMode, useUiMode } from '@/hooks/useUiMode'
import { UI_MODE_DISMISSED_STORAGE_KEY } from '@/lib/uiMode'
import { ModePicker } from './ModePicker'

/** ModeCard asks root once where Levelrail runs; skipping or choosing hides it for good. */
export function ModeCard() {
  const { t } = useTranslation('dashboard')
  const isRoot = useIsRoot()
  const { mode, dismissed, loaded } = useUiMode()
  if (!isRoot || !loaded || mode !== null || dismissed) return null
  return (
    <section
      aria-label={t('mode.title')}
      className="space-y-2 rounded-lg border border-border bg-card p-3"
    >
      <div className="flex items-center gap-2">
        <h2 className="min-w-0 flex-1 text-sm font-semibold text-foreground">
          {t('mode.title')}
        </h2>
        <button
          type="button"
          aria-label={t('mode.skip')}
          onClick={() => {
            setLocalMode(UI_MODE_DISMISSED_STORAGE_KEY, '1')
          }}
          className="rounded-full p-1 text-muted-foreground hover:bg-muted hover:text-foreground"
        >
          <XGlassIcon aria-hidden className="size-4.5" />
        </button>
      </div>
      <ModePicker
        current={null}
        onDone={() => {
          setLocalMode(UI_MODE_DISMISSED_STORAGE_KEY, '1')
        }}
      />
    </section>
  )
}
