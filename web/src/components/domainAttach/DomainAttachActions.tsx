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
  variant = 'outline',
  open: controlled,
  onOpenChange,
}: Readonly<{
  appId?: string
  label?: string
  variant?: 'default' | 'outline'
  /** Set both when other links on the page open the same dialog. */
  open?: boolean
  onOpenChange?: (open: boolean) => void
}>) {
  const { t } = useTranslation('domainAttach')
  const [own, setOwn] = useState(false)
  const open = controlled ?? own
  const setOpen = onOpenChange ?? setOwn
  return (
    <>
      <Button
        type="button"
        size="sm"
        variant={variant}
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
