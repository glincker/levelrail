import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Dialog, DialogContent, DialogTrigger } from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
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
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger
        render={<Button type="button" variant="outline" size="sm" />}
      >
        {t('edit')}
      </DialogTrigger>
      <DialogContent className="flex max-h-[90dvh] min-w-0 flex-col overflow-hidden sm:max-h-[90dvh] sm:max-w-xl">
        <Suspense fallback={<PageSpinner />}>
          <ShareFlow
            share={share}
            onClose={() => {
              setOpen(false)
            }}
          />
        </Suspense>
      </DialogContent>
    </Dialog>
  )
}
