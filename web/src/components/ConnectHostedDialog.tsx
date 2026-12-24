import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CloudGlassIcon } from '@thesvg/ui-react'
import { DialogTrigger } from '@/components/ui/dialog'
import { ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { PageSpinner } from '@/components/ui/page-spinner'

// The flow loads on first open so the Databases page bundle stays small.
const HostedConnectFlow = lazy(() =>
  import('./hostedConnect/HostedConnectFlow').then((m) => ({
    default: m.HostedConnectFlow,
  })),
)

export function ConnectHostedDialog({
  compact = false,
}: Readonly<{ compact?: boolean }>) {
  const { t } = useTranslation('databases')
  const [open, setOpen] = useState(false)
  return (
    <ModalShell
      open={open}
      onOpenChange={setOpen}
      size="md"
      trigger={
        <DialogTrigger
          render={
            <Button
              type="button"
              size={compact ? 'xs' : 'sm'}
              variant="outline"
            />
          }
        >
          {compact ? null : (
            <CloudGlassIcon className="size-5" aria-hidden="true" />
          )}
          {t(compact ? 'where.hostedAction' : 'external.hosted.trigger')}
        </DialogTrigger>
      }
      focusBody
    >
      <Suspense fallback={<PageSpinner />}>
        <HostedConnectFlow
          onClose={() => {
            setOpen(false)
          }}
        />
      </Suspense>
    </ModalShell>
  )
}
