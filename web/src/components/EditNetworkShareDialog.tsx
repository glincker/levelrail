import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { PageSpinner } from '@/components/ui/page-spinner'
import type { NetworkShare } from '../types/networkShare'

const ShareFlow = lazy(() =>
  import('./networkShares/ShareFlow').then((m) => ({ default: m.ShareFlow })),
)

export function EditNetworkShareDialog({
  share,
}: Readonly<{ share: NetworkShare }>) {
  const { t } = useTranslation('networkShareEdit')
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        aria-haspopup="dialog"
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('edit')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="md"
        title={t('title', { name: share.name })}
        subtitle={t('description')}
      >
        <Suspense fallback={<PageSpinner />}>
          <ShareFlow
            share={share}
            onClose={() => {
              setOpen(false)
            }}
          />
        </Suspense>
      </ModalShell>
    </>
  )
}
