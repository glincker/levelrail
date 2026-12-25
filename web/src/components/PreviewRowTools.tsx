import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import type { PreviewEnvironment } from '../types/previewEnvironment'

const PreviewShareDialog = lazy(() => import('./PreviewShareDialog'))
const PreviewCompareDialog = lazy(() => import('./PreviewCompareDialog'))

// Opens the compare and share dialogs of one preview, each loaded on first use.
export function PreviewRowTools({
  appName,
  preview,
}: {
  appName: string
  preview: PreviewEnvironment
}) {
  const { t } = useTranslation('previews')
  const [open, setOpen] = useState<'compare' | 'share' | null>(null)
  const close = () => setOpen(null)
  // A public preview needs no link, its address already works.
  const shareable =
    preview.status === 'active' && preview.domain && preview.gated !== false
  const deployed =
    preview.status !== 'awaiting_approval' &&
    preview.status !== 'limit_reached' &&
    preview.status !== 'removing'

  return (
    <>
      {deployed ? (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          aria-label={t('compare.label', { number: preview.pr_number })}
          onClick={() => setOpen('compare')}
        >
          {t('compare.button')}
        </Button>
      ) : null}
      {shareable ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          aria-label={t('share.label', { number: preview.pr_number })}
          onClick={() => setOpen('share')}
        >
          {t('share.button')}
        </Button>
      ) : null}
      <Suspense fallback={null}>
        {open === 'compare' ? (
          <PreviewCompareDialog
            appName={appName}
            prNumber={preview.pr_number}
            onClose={close}
          />
        ) : null}
        {open === 'share' ? (
          <PreviewShareDialog
            appName={appName}
            prNumber={preview.pr_number}
            onClose={close}
          />
        ) : null}
      </Suspense>
    </>
  )
}
