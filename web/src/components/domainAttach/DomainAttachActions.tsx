import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'

// Both dialogs load on click so the Domains chunk only carries this trigger.
const Attach = lazy(() =>
  import('./AttachDialog').then((m) => ({ default: m.AttachDialog })),
)
const Detach = lazy(() =>
  import('./DetachDialog').then((m) => ({ default: m.DetachDialog })),
)

export function DomainAttachButton({
  appId,
  label,
}: Readonly<{ appId?: string; label?: string }>) {
  const { t } = useTranslation('domainAttach')
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => setOpen(true)}
      >
        {label ?? t('add')}
      </Button>
      {open ? (
        <Suspense fallback={null}>
          <Attach appId={appId} onClose={() => setOpen(false)} />
        </Suspense>
      ) : null}
    </>
  )
}

// Rendered inside a row menu: the parent owns open so the menu can close.
export function DetachHost({
  appId,
  hostname,
  onClose,
}: Readonly<{ appId: string; hostname: string; onClose: () => void }>) {
  return (
    <Suspense fallback={null}>
      <Detach appId={appId} hostname={hostname} onClose={onClose} />
    </Suspense>
  )
}

// ref: 2ecb968a9118
