import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { toast } from '@/components/ui/toast'
import { useHubStepUp } from '../../../hooks/useHubStepUp'
import {
  isBucketInUse,
  isBucketNotEmpty,
  isServerError,
  previewDeleteBucket,
  r2Key,
  useDeleteBucket,
  type R2Bucket,
} from '../../../queries/cloudflareR2'
import { R2PlanView } from './R2PlanView'
import { r2ErrorMessage } from './r2Model'

export function DeleteBucketSheet({
  bucket,
  onClose,
}: Readonly<{ bucket: R2Bucket; onClose: () => void }>) {
  const { t } = useTranslation('cloudflareHub')
  const del = useDeleteBucket()
  const [force, setForce] = useState(false)
  const [error, setError] = useState('')
  const stepUp = useHubStepUp('cloudflare', (e) =>
    setError(r2ErrorMessage(e, t)),
  )
  // The dry run reports not-empty and in-use before anything is touched.
  const preview = useQuery({
    queryKey: [...r2Key, bucket.name, 'delete-preview', force],
    queryFn: () => previewDeleteBucket(bucket.name, force),
    retry: false,
    gcTime: 0,
  })
  const inUse = isBucketInUse(preview.error)
  const notEmpty = isBucketNotEmpty(preview.error)
  // The in-use check could not read backup targets; the delete may work on retry.
  const checkFailed = isServerError(preview.error)
  const apply = () => {
    setError('')
    void stepUp.run(async () => {
      await del.mutateAsync({ name: bucket.name, force })
      toast.add({ type: 'success', title: t('r2.deleted') })
      onClose()
    }, preview.data?.step_up?.reason)
  }
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="overflow-y-auto sm:max-w-md">
        <SheetHeader>
          <SheetTitle>{t('r2.deleteTitle')}</SheetTitle>
          <SheetDescription>
            {t('r2.deleteBody', { name: bucket.name })}
          </SheetDescription>
        </SheetHeader>
        <div className="grid gap-3 px-4 pb-4" aria-live="polite">
          {preview.isPending ? (
            <p className="text-xs text-muted-foreground">{t('r2.checking')}</p>
          ) : null}
          {inUse ? (
            <div role="alert" className="grid gap-2 text-sm">
              <p>{r2ErrorMessage(preview.error, t)}</p>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="w-fit"
                onClick={() => setForce(true)}
              >
                {t('r2.deleteForce')}
              </Button>
            </div>
          ) : null}
          {notEmpty ? (
            <p role="alert" className="text-sm">
              {r2ErrorMessage(preview.error, t)}
            </p>
          ) : null}
          {checkFailed ? (
            <div role="alert" className="grid gap-2 text-sm">
              <p>{t('r2.err.checkFailed')}</p>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="w-fit"
                disabled={preview.isFetching}
                onClick={() => void preview.refetch()}
              >
                {t('r2.retry')}
              </Button>
            </div>
          ) : null}
          {preview.isError && !inUse && !notEmpty && !checkFailed ? (
            <p role="alert" className="text-sm text-destructive">
              {r2ErrorMessage(preview.error, t)}
            </p>
          ) : null}
          {preview.data ? (
            <div role="status" className="grid gap-2">
              <R2PlanView result={preview.data} />
              <p className="text-sm">
                {force ? t('r2.deletePlanForce') : t('r2.deletePlan')}
              </p>
            </div>
          ) : null}
          {error ? (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          ) : null}
        </div>
        <SheetFooter className="flex-row justify-end">
          <Button type="button" variant="ghost" onClick={onClose}>
            {t('cancel')}
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={!preview.data || del.isPending}
            onClick={apply}
          >
            {t('r2.deleteConfirm')}
          </Button>
        </SheetFooter>
        {stepUp.dialog}
      </SheetContent>
    </Sheet>
  )
}

// ref: e00e3ac8ba68
