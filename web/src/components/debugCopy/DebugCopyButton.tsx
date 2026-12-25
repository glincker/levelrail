import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TerminalGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useAbilities } from '../../hooks/useAbilities'

// Lazy: the terminal library is only needed once someone debugs a version.
const DebugCopySheet = lazy(() =>
  import('./DebugCopySheet').then((m) => ({ default: m.DebugCopySheet })),
)

/** Opens the debug shell drawer. Hidden without the root ability, which the server requires. */
export function DebugCopyButton({
  appName,
  deployId,
}: {
  appName: string
  /** The deploy whose version to open; the current version when absent. */
  deployId?: string
}) {
  const { t } = useTranslation('debugCopy')
  const { can } = useAbilities()
  const [open, setOpen] = useState(false)
  if (!can('root')) return null
  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() => {
          setOpen(true)
        }}
      >
        <TerminalGlassIcon className="size-5" data-icon="inline-start" />
        {t('button')}
      </Button>
      {open ? (
        <Suspense fallback={null}>
          <DebugCopySheet
            appName={appName}
            deployId={deployId}
            onClose={() => {
              setOpen(false)
            }}
          />
        </Suspense>
      ) : null}
    </>
  )
}
