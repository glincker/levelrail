import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '../../hooks/useIsRoot'
import { useDeleteDnsRecord, useDnsRecords } from '../../queries/dnsRecords'
import { staleAaaaRecords } from '../../lib/staleAaaaRecords'

interface Props {
  appName: string
  domain: string
  addresses: string[]
  onRemoved: () => void
}

/** Removes the leftover AAAA records when a connected DNS account holds them. */
export function RemoveStaleAaaa(props: Readonly<Props>) {
  return useIsRoot() ? <RemoveButton {...props} /> : null
}

function RemoveButton({ appName, domain, addresses, onRemoved }: Props) {
  const { t } = useTranslation('domains')
  const records = useDnsRecords(appName, domain)
  const remove = useDeleteDnsRecord(appName, domain)
  const [open, setOpen] = useState(false)
  const stale = records.data
    ? staleAaaaRecords(records.data, domain, addresses)
    : []
  if (stale.length === 0) return null

  const onConfirm = async () => {
    try {
      for (const record of stale) await remove.mutateAsync(record)
      setOpen(false)
      onRemoved()
    } catch (err) {
      toast.add({
        title: err instanceof Error ? err.message : String(err),
        type: 'error',
      })
    }
  }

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
        {t('dnsCheck.staleIpv6.remove')}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        tone="destructive"
        title={t('dnsCheck.staleIpv6.removeTitle')}
        description={t('dnsCheck.staleIpv6.removeDescription', {
          domain,
          provider: records.data?.provider,
        })}
        consequences={stale.map((r) => `AAAA ${r.value}`)}
        confirmLabel={t('dnsCheck.staleIpv6.remove')}
        pending={remove.isPending}
        onConfirm={() => void onConfirm()}
      />
    </>
  )
}

// ref: 83fc40621b87
