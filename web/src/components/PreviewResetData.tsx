import { useState } from 'react'
import { RefreshCwGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { useResetPreviewData } from '../queries/previewReset'

// PreviewResetData recreates a preview's own database after a typed confirm.
export function PreviewResetData({
  appName,
  prNumber,
  previewApp,
}: {
  appName: string
  prNumber: number
  previewApp: string
}) {
  const t = useUntypedNamespaceT('previews')
  const [open, setOpen] = useState(false)
  const reset = useResetPreviewData(appName)

  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => {
          setOpen(true)
        }}
      >
        <RefreshCwGlassIcon size="1.4em" />
        {t('reset.button')}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={t('reset.title', { number: prNumber })}
        description={t('reset.description')}
        confirmLabel={t('reset.button')}
        tone="destructive"
        requireTyped={previewApp}
        pending={reset.isPending}
        onConfirm={() => {
          reset.mutate(
            { prNumber, confirm: previewApp },
            {
              onSuccess: () => {
                setOpen(false)
                toast.add({ title: t('reset.started'), type: 'success' })
              },
              onError: (error) => {
                toast.add({
                  title: t('reset.error'),
                  description: error.message,
                  type: 'error',
                })
              },
            },
          )
        }}
      />
    </>
  )
}

// ref: 74210e21be09
