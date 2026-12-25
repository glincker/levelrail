import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { SlidersHorizontalGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useIsRoot } from '../../hooks/useIsRoot'

const RuntimeSettingsDialog = lazy(() => import('./RuntimeSettingsDialog'))

/** Opens the given runtime settings for editing. Renders nothing for people who cannot change them. */
export function RuntimeSettingsButton({
  title,
  settingKeys,
  onClosed,
}: {
  /** Names the dialog and the button for screen readers. */
  title: string
  settingKeys: readonly string[]
  /** Refetch whatever the host page shows from these settings. */
  onClosed?: () => void
}) {
  const { t } = useTranslation('inlineSettings')
  const isRoot = useIsRoot()
  const [open, setOpen] = useState(false)
  if (!isRoot) return null
  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        aria-label={t('changeLabel', { title })}
        onClick={() => {
          setOpen(true)
        }}
      >
        <SlidersHorizontalGlassIcon size="1.4em" aria-hidden="true" />
        {t('change')}
      </Button>
      {open ? (
        <Suspense fallback={null}>
          <RuntimeSettingsDialog
            title={title}
            settingKeys={settingKeys}
            onClose={() => {
              setOpen(false)
              onClosed?.()
            }}
          />
        </Suspense>
      ) : null}
    </>
  )
}

// ref: 0dab7c28799f
