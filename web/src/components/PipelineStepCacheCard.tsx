import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BroomGlassIcon, DatabaseGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { formatBytes } from '../lib/format'
import { ApiError } from '../lib/apiError'
import { LoadError } from './LoadError'
import {
  useClearPipelineStepCache,
  usePipelineStepCache,
} from '../queries/pipelineRunActions'

// Hidden when the server has no step cache (404, 501) or forbids it (403).
export function PipelineStepCacheCard({ appName }: { appName: string }) {
  const { t } = useTranslation('pipelines')
  const { data, error, refetch } = usePipelineStepCache(appName)
  const clear = useClearPipelineStepCache(appName)
  const [open, setOpen] = useState(false)
  if (error && !data) {
    const quiet =
      error instanceof ApiError && [403, 404, 501].includes(error.status)
    return quiet ? null : (
      <LoadError
        title={t('stepCache.title')}
        error={error}
        onRetry={() => void refetch()}
      />
    )
  }
  if (!data) return null
  const entries = data.entries ?? []
  return (
    <section className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border p-4">
      <div>
        <h2 className="flex items-center gap-1.5 text-sm font-semibold text-foreground">
          <DatabaseGlassIcon
            className="size-5 text-muted-foreground"
            aria-hidden="true"
          />
          {t('stepCache.title')}
        </h2>
        <p className="mt-1 text-xs text-muted-foreground">
          {t('stepCache.summary', {
            size: formatBytes(data.total_bytes),
            count: entries.length,
          })}
        </p>
      </div>
      <Button
        variant="outline"
        size="sm"
        disabled={entries.length === 0 || clear.isPending}
        onClick={() => setOpen(true)}
      >
        <BroomGlassIcon size="1.4em" aria-hidden="true" />
        {t('stepCache.clear')}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        tone="destructive"
        title={t('stepCache.confirmTitle')}
        description={t('stepCache.confirmBody')}
        confirmLabel={t('stepCache.clear')}
        pending={clear.isPending}
        onConfirm={() =>
          clear.mutate(undefined, {
            onSuccess: (res) =>
              toast.add({
                title: t('stepCache.cleared', {
                  count: res.removed,
                  size: formatBytes(res.freed_bytes),
                }),
                type: 'success',
              }),
            onError: (e) => toast.add({ title: e.message, type: 'error' }),
            onSettled: () => setOpen(false),
          })
        }
      />
    </section>
  )
}
