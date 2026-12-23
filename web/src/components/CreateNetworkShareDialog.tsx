import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { PageSpinner } from '@/components/ui/page-spinner'
import type { ShareValues } from './networkShares/logic'

const ShareFlow = lazy(() =>
  import('./networkShares/ShareFlow').then((m) => ({ default: m.ShareFlow })),
)

// POST /api/v1/network-shares needs write:sensitive for an SMB share because
// the password travels in the request body.
export function CreateNetworkShareDialog({
  prefill,
  triggerLabel,
}: Readonly<{ prefill?: Partial<ShareValues>; triggerLabel?: string }> = {}) {
  const { t } = useTranslation('settings')
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button
        type="button"
        variant={prefill ? 'outline' : 'default'}
        size={prefill ? 'sm' : 'default'}
        aria-haspopup="dialog"
        onClick={() => {
          setOpen(true)
        }}
      >
        <PlusGlassIcon size="1.4em" aria-hidden="true" />
        {triggerLabel ?? t('networkSharesPage.dialog.open')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="md"
        title={t('networkSharesPage.dialog.title')}
        subtitle={t('networkSharesPage.dialog.description')}
      >
        <Suspense fallback={<PageSpinner />}>
          <ShareFlow
            prefill={prefill}
            onClose={() => {
              setOpen(false)
            }}
          />
        </Suspense>
      </ModalShell>
    </>
  )
}
