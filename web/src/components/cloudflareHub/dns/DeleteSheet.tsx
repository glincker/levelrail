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
import { hubStepUpMessage, useHubStepUp } from '../../../hooks/useHubStepUp'
import {
  dnsDryRun,
  isNotManaged,
  useDeleteDnsRecord,
  type DnsRecord,
} from '../../../queries/cloudflareDnsEditor'

export function DeleteSheet({
  zone,
  zoneName,
  record,
  onClose,
}: Readonly<{
  zone: string
  zoneName: string
  record: DnsRecord
  onClose: () => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const del = useDeleteDnsRecord()
  const [error, setError] = useState('')
  const [conflict, setConflict] = useState(false)
  // The server returns the record it would delete; nothing is written.
  const preview = useQuery({
    queryKey: ['cloudflare', 'dns', zone, 'delete-preview', record.id],
    queryFn: () => dnsDryRun({ zone, id: record.id, del: true }),
    retry: false,
    gcTime: 0,
    staleTime: 0,
  })
  const notManaged = conflict || isNotManaged(preview.error)
  const rows = preview.data?.plan.delete ?? []
  const stepUp = useHubStepUp('cloudflare', (e) =>
    setError(hubStepUpMessage(e, t)),
  )
  const run = async (force: boolean) => {
    await del.mutateAsync({ zone, id: record.id, force })
    toast.add({ type: 'success', title: t('dnsEd.deleted') })
    onClose()
  }
  const confirm = () => {
    setError('')
    void run(false).catch((err: unknown) => {
      if (isNotManaged(err)) setConflict(true)
      else setError(err instanceof Error ? err.message : String(err))
    })
  }
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="sm:max-w-md">
        <SheetHeader>
          <SheetTitle>{t('dnsEd.deleteTitle')}</SheetTitle>
          <SheetDescription>
            {t('dnsEd.deleteBody', { name: record.name, zone: zoneName })}
          </SheetDescription>
        </SheetHeader>
        {rows.map((r) => (
          <dl
            key={r.id}
            className="mx-4 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 rounded-lg bg-muted p-3 font-mono text-xs"
          >
            <dt className="text-muted-foreground">{r.type}</dt>
            <dd className="min-w-0 break-all">{r.name}</dd>
            <dt className="text-muted-foreground">{t('dnsEd.colContent')}</dt>
            <dd className="min-w-0 break-all">{r.content}</dd>
          </dl>
        ))}
        {preview.isPending ? (
          <p className="mx-4 text-xs text-muted-foreground" aria-live="polite">
            {t('dnsEd.checking')}
          </p>
        ) : null}
        {preview.isError && !isNotManaged(preview.error) ? (
          <div className="mx-4">
            <LoadError
              error={preview.error}
              onRetry={() => void preview.refetch()}
            />
          </div>
        ) : null}
        {notManaged ? (
          <div role="alert" className="mx-4 grid gap-1 text-sm">
            <p>{t('dnsEd.notManaged')}</p>
            <p className="text-xs text-muted-foreground">
              {t('dnsEd.notManagedBody')}
            </p>
          </div>
        ) : null}
        {error ? (
          <p role="alert" className="mx-4 text-sm text-destructive">
            {error}
          </p>
        ) : null}
        <SheetFooter className="flex-row justify-end">
          <Button type="button" variant="ghost" onClick={onClose}>
            {t('dnsEd.cancel')}
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={
              del.isPending ||
              (preview.isPending && !notManaged) ||
              (preview.isError && !notManaged)
            }
            onClick={
              notManaged ? () => void stepUp.run(() => run(true)) : confirm
            }
          >
            {notManaged ? t('dnsEd.deleteAnyway') : t('dnsEd.deleteConfirm')}
          </Button>
        </SheetFooter>
        {stepUp.dialog}
      </SheetContent>
    </Sheet>
  )
}

// ref: 5bea1d1f27a4
