import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import {
  useDeleteDnsLeftovers,
  type DnsLeftover,
} from '../../queries/dnsLeftovers'

export function DeleteLeftoversDialog({
  zone,
  records,
  onClose,
}: {
  zone: string
  records: DnsLeftover[]
  onClose: () => void
}) {
  const { t } = useTranslation('dnsLeftovers')
  const del = useDeleteDnsLeftovers(zone)
  return (
    <ModalShell
      open
      onOpenChange={(o) => (o ? undefined : onClose())}
      size="md"
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>
            {t('dialog.title', { count: records.length })}
          </DialogTitle>
          <DialogDescription>{t('dialog.lead')}</DialogDescription>
        </ModalHeader>
        <p className="text-sm">{t('dialog.backup')}</p>
        <ul className="space-y-1 font-mono text-xs break-all">
          {records.map((r) => {
            const outcome = del.data?.results.find(
              (x) => x.name === r.name && x.type === r.type,
            )
            return (
              <li key={`${r.name}/${r.type}`}>
                {r.fqdn} {r.type} {r.values.join(', ')}
                {outcome ? (
                  <span className="font-sans">
                    {' '}
                    {t(`result.${outcome.result}`)} {outcome.error}
                  </span>
                ) : null}
              </li>
            )
          })}
        </ul>
        {del.error ? (
          <p role="alert" className="text-sm text-destructive">
            {del.error.message}
          </p>
        ) : null}
        <ModalFooter>
          <Button variant="outline" onClick={onClose}>
            {del.data ? t('dialog.close') : t('dialog.cancel')}
          </Button>
          {del.data ? null : (
            <Button
              variant="destructive"
              disabled={del.isPending}
              onClick={() => del.mutate(records)}
            >
              {t('dialog.confirm')}
            </Button>
          )}
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

// ref: f48a531fc433
