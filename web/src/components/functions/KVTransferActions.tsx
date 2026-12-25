import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { saveBlobAs } from '../../lib/visitorsExport'
import {
  KVTooManyToExport,
  useExportKV,
} from '../../queries/functionKvTransfer'

const ImportKVDialog = lazy(() => import('./ImportKVDialog'))

/** Export to a file and import from one, for a function's key-value store. */
export function KVTransferActions({
  name,
  prefix,
  enabled,
}: Readonly<{ name: string; prefix: string; enabled: boolean }>) {
  const { t } = useTranslation('functions')
  const exportKeys = useExportKV(name)
  const [open, setOpen] = useState<'export' | 'import' | null>(null)
  const error = exportKeys.error
  const run = useRef<AbortController | null>(null)
  useEffect(() => () => run.current?.abort(), [])

  return (
    <>
      <Button
        type="button"
        variant="outline"
        onClick={() => {
          exportKeys.reset()
          setOpen('export')
        }}
      >
        {t('transfer.export')}
      </Button>
      <Button
        type="button"
        variant="outline"
        disabled={!enabled}
        onClick={() => setOpen('import')}
      >
        {t('transfer.import')}
      </Button>
      <ConfirmDialog
        open={open === 'export'}
        onOpenChange={(next) => {
          if (next) return
          run.current?.abort()
          setOpen(null)
        }}
        title={t('transfer.exportTitle', { name })}
        description={t('transfer.exportWarning')}
        confirmLabel={t('transfer.download')}
        pending={exportKeys.isPending}
        error={
          error instanceof KVTooManyToExport
            ? t('transfer.tooMany', { number: error.count })
            : (error?.message ?? null)
        }
        onConfirm={() => {
          const controller = new AbortController()
          run.current = controller
          const request = { prefix, signal: controller.signal }
          exportKeys.mutate(request, {
            onSuccess: (out) => {
              if (controller.signal.aborted) return
              saveBlobAs(
                new Blob([out.json], { type: 'application/json' }),
                `${name}-kv.json`,
              )
              toast.add({
                title: t('transfer.exported', { number: out.exported }),
                description:
                  out.skipped.length > 0
                    ? t('transfer.notExported', {
                        keys: out.skipped.join(', '),
                      })
                    : undefined,
                type: out.skipped.length > 0 ? 'error' : 'success',
              })
              setOpen(null)
            },
          })
        }}
      />
      {open === 'import' ? (
        <Suspense fallback={null}>
          <ImportKVDialog name={name} onClose={() => setOpen(null)} />
        </Suspense>
      ) : null}
    </>
  )
}

// ref: 70a75e618a32
