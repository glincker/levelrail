import { RefreshCwGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useTeardownPreviewEnvironment } from '../queries/previewEnvironments'
import type { PreviewEnvironment } from '../types/previewEnvironment'

/** What a removal left behind, what happens next, and a button that retries it now. */
export function PreviewRemovalRetry({
  preview,
}: {
  preview: PreviewEnvironment
}) {
  const { t } = useTranslation('previews')
  const teardown = useTeardownPreviewEnvironment(preview.app_name)
  const number = preview.pr_number

  function retry() {
    teardown.mutate(number, {
      onSuccess: (outcome) => {
        toast.add(
          outcome === 'removed'
            ? { title: t('teardown.success', { number }), type: 'success' }
            : { title: t('teardown.partial', { number }), type: 'warning' },
        )
      },
      onError: (error) => {
        toast.add({
          title: t('teardown.error'),
          description: error.message,
          type: 'error',
        })
      },
    })
  }

  return (
    <div className="flex basis-full flex-wrap items-center justify-between gap-2 rounded-md bg-muted/40 p-2 text-xs">
      <div className="min-w-0 space-y-1">
        <p className="break-words text-destructive">{preview.status_reason}</p>
        <p className="text-muted-foreground">{t('teardown.leftNext')}</p>
      </div>
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={teardown.isPending}
        aria-label={t('teardown.retryLabel', { number })}
        onClick={retry}
      >
        <RefreshCwGlassIcon size="1.4em" aria-hidden="true" />
        {t('teardown.retry')}
      </Button>
    </div>
  )
}

// ref: 1c5e150a9d3c
