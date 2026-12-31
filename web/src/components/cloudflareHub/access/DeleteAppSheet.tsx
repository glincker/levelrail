import { LoadError } from '@/components/LoadError'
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
  accessKey,
  isAccessUnmanaged,
  previewDeleteAccessApp,
  useDeleteAccessApp,
  type AccessApp,
} from '../../../queries/cloudflareAccess'
import { AccessPlanView } from './AccessPlanView'
import { accessErrorMessage } from './accessModel'

export function DeleteAppSheet({
  app,
  onClose,
}: Readonly<{ app: AccessApp; onClose: () => void }>) {
  const { t } = useTranslation('cloudflareHub')
  const del = useDeleteAccessApp()
  const [force, setForce] = useState(false)
  const [error, setError] = useState('')
  const stepUp = useHubStepUp('cloudflare', (e) =>
    setError(accessErrorMessage(e, t)),
  )
  // The dry run reports an unmanaged app and what the host becomes without Access.
  const preview = useQuery({
    queryKey: [...accessKey, app.id, 'delete-preview', force],
    queryFn: () => previewDeleteAccessApp(app.id, force),
    retry: false,
    gcTime: 0,
  })
  const unmanaged = isAccessUnmanaged(preview.error)
  const apply = () => {
    setError('')
    void stepUp.run(async () => {
      await del.mutateAsync({ id: app.id, force })
      toast.add({ type: 'success', title: t('access.deleted') })
      onClose()
    }, preview.data?.step_up?.reason)
  }
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="overflow-y-auto sm:max-w-md">
        <SheetHeader>
          <SheetTitle>{t('access.deleteTitle')}</SheetTitle>
          <SheetDescription>
            {t('access.deleteBody', { domain: app.domain })}
          </SheetDescription>
        </SheetHeader>
        <div className="grid gap-3 px-4 pb-4" aria-live="polite">
          {preview.isPending ? (
            <p className="text-xs text-muted-foreground">{t('r2.checking')}</p>
          ) : null}
          {unmanaged ? (
            <div role="alert" className="grid gap-2 text-sm">
              <p>{t('access.err.unmanaged')}</p>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="w-fit"
                onClick={() => setForce(true)}
              >
                {t('access.deleteForce')}
              </Button>
            </div>
          ) : null}
          {preview.isError && !unmanaged ? (
            <LoadError
              title={accessErrorMessage(preview.error, t)}
              error={preview.error}
              onRetry={() => void preview.refetch()}
            />
          ) : null}
          {preview.data ? <AccessPlanView result={preview.data} /> : null}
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
            {t('access.deleteConfirm')}
          </Button>
        </SheetFooter>
        {stepUp.dialog}
      </SheetContent>
    </Sheet>
  )
}

// ref: b236b07cc24e
