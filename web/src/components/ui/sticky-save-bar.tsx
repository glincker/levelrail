import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useUnsavedGuard } from '@/hooks/useUnsavedGuard'

export interface StickySaveBarProps {
  dirtyCount: number
  onSave: () => void
  onDiscard: () => void
  saving?: boolean
}

// One bar per form: shows only while dirty, owns the leave guard and Cmd/Ctrl+S.
export function StickySaveBar({
  dirtyCount,
  onSave,
  onDiscard,
  saving = false,
}: StickySaveBarProps) {
  const { t } = useTranslation('common')
  const dirty = dirtyCount > 0
  const guard = useUnsavedGuard(dirty)

  useEffect(() => {
    if (!dirty) return
    const onKey = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 's') {
        event.preventDefault()
        if (!saving) onSave()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => {
      window.removeEventListener('keydown', onKey)
    }
  }, [dirty, saving, onSave])

  return (
    <>
      {guard}
      {dirty ? (
        <div
          role="region"
          aria-label={t('stickySaveBar.label')}
          className="sticky bottom-[calc(4.5rem+env(safe-area-inset-bottom))] z-20 md:bottom-3 flex items-center justify-between gap-3 rounded-lg border border-border bg-card px-3 py-2 shadow-md"
        >
          <span className="text-sm text-muted-foreground" aria-live="polite">
            {t('stickySaveBar.changed', { count: dirtyCount })}
          </span>
          <div className="flex items-center gap-2">
            <Button
              type="button"
              size="sm"
              variant="ghost"
              onClick={onDiscard}
              disabled={saving}
            >
              {t('stickySaveBar.discard')}
            </Button>
            <Button type="button" size="sm" onClick={onSave} disabled={saving}>
              {saving ? t('stickySaveBar.saving') : t('stickySaveBar.save')}
            </Button>
          </div>
        </div>
      ) : null}
    </>
  )
}

// ref: 415872e821b4
