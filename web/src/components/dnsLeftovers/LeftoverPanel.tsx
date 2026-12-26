import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { useDnsLeftovers, type DnsLeftover } from '../../queries/dnsLeftovers'
import { DeleteLeftoversDialog } from './DeleteLeftoversDialog'

const keyOf = (r: DnsLeftover) => `${r.name}/${r.type}`

export function LeftoverPanel({ zone }: { zone: string }) {
  const { t } = useTranslation('dnsLeftovers')
  const { data, error, isPending } = useDnsLeftovers(zone)
  const [picked, setPicked] = useState<ReadonlySet<string>>(new Set())
  const [confirming, setConfirming] = useState<DnsLeftover[] | null>(null)

  if (isPending) return <p className="text-sm">{t('checking')}</p>
  // A failed rescan keeps the earlier answer, so delete results stay on screen.
  if (!data) {
    return (
      <p role="alert" className="text-sm text-destructive">
        {t('failed', { error: error?.message ?? '' })}
      </p>
    )
  }
  const rows = data.records.filter((r) => r.deletable)
  const missing = data.records.filter((r) => r.group === 'missing_target')
  const selected = rows.filter((r) => picked.has(keyOf(r)))
  const inUse = data.records.filter((r) => r.group === 'in_use').length
  const elsewhere = data.records.filter((r) => r.group === 'elsewhere').length

  function toggle(row: DnsLeftover, on: boolean) {
    const next = new Set(picked)
    if (on) next.add(keyOf(row))
    else next.delete(keyOf(row))
    setPicked(next)
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3 text-sm">
        <p>
          {t('summary', { count: rows.length, total: data.records.length })}
        </p>
        {error ? (
          <p role="alert" className="text-destructive">
            {t('failed', { error: error.message })}
          </p>
        ) : null}
        {data.zone_is_base ? <p>{t('zoneIsBase')}</p> : null}
        {data.references_checked ? null : <p>{t('notChecked')}</p>}
        {data.address_known ? null : <p>{t('addressUnknown')}</p>}
        {data.released_checked === false ? (
          <p>{t('releasedNotChecked')}</p>
        ) : null}
        {rows.some((r) => r.reason === 'released_address') ? (
          <p role="note" className="text-destructive">
            {t('releasedReused')}
          </p>
        ) : null}
        <ul className="space-y-2">
          {missing.map((r) => (
            <li key={keyOf(r)}>
              <p className="font-mono text-xs break-all">
                {r.fqdn} {r.type} {r.values.join(', ')}
              </p>
              <p className="text-muted-foreground">
                {t('reason.target_missing')}
              </p>
            </li>
          ))}
          {rows.map((r) => (
            <li key={keyOf(r)} className="flex items-start gap-2">
              <Checkbox
                aria-label={t('select', { name: r.fqdn, type: r.type })}
                checked={picked.has(keyOf(r))}
                onCheckedChange={(v) => toggle(r, v === true)}
              />
              <div className="min-w-0">
                <p className="font-mono text-xs break-all">
                  {r.fqdn} {r.type} {r.values.join(', ')}
                </p>
                <p className="text-muted-foreground">
                  {t(`reason.${r.reason}`)}
                </p>
              </div>
            </li>
          ))}
        </ul>
        <p className="text-muted-foreground">
          {data.restricted ? null : `${t('inUse', { count: inUse })} `}
          {t('elsewhere', { count: elsewhere })}
        </p>
        {rows.length > 0 ? (
          <Button
            size="sm"
            variant="destructive"
            disabled={selected.length === 0}
            onClick={() => setConfirming(selected)}
          >
            {t('delete', { count: selected.length })}
          </Button>
        ) : null}
      </CardContent>
      {confirming ? (
        <DeleteLeftoversDialog
          zone={zone}
          records={confirming}
          onClose={() => {
            setConfirming(null)
            setPicked(new Set())
          }}
        />
      ) : null}
    </Card>
  )
}

// ref: 3c14d5ed39d7
