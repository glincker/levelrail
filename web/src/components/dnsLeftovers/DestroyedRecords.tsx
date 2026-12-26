import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import {
  useReleasedRecords,
  type DnsLeftover,
} from '../../queries/dnsLeftovers'
import { DeleteLeftoversDialog } from './DeleteLeftoversDialog'
import { LoadError } from '../LoadError'

const keyOf = (zone: string, r: DnsLeftover) => `${zone}/${r.name}/${r.type}`

/** DestroyedRecords lists, across zones, records still pointing at destroyed servers. */
export function DestroyedRecords({ zones }: { zones: string[] }) {
  const { t } = useTranslation('dnsLeftovers')
  const { data, isPending, error, refetch } = useReleasedRecords(zones)
  const [picked, setPicked] = useState<ReadonlySet<string>>(new Set())
  const [confirming, setConfirming] = useState<{
    zone: string
    records: DnsLeftover[]
  } | null>(null)

  if (error && !data) {
    return <LoadError error={error} onRetry={() => void refetch()} />
  }
  if (isPending || !data) {
    return <p className="text-sm">{t('destroyed.checking')}</p>
  }
  const found = data.filter((z) => z.records.length > 0)
  const failed = data.filter((z) => z.error !== undefined)
  const releasedUnknown = data.some((z) => z.releasedUnknown)
  const complete =
    failed.length === 0 &&
    !releasedUnknown &&
    !data.some((z) => z.referencesUnchecked)

  function toggle(key: string, on: boolean) {
    const next = new Set(picked)
    if (on) next.add(key)
    else next.delete(key)
    setPicked(next)
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('destroyed.title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3 text-sm">
        {failed.map((z) => (
          <p key={z.zone} role="alert" className="text-destructive">
            {t('destroyed.zoneFailed', { zone: z.zone, error: z.error })}
          </p>
        ))}
        {releasedUnknown ? <p>{t('releasedNotChecked')}</p> : null}
        {data.some((z) => z.referencesUnchecked) ? (
          <p>{t('notChecked')}</p>
        ) : null}
        {found.length === 0 && complete ? <p>{t('destroyed.none')}</p> : null}
        {found.length > 0 ? (
          <p role="note" className="text-destructive">
            {t('releasedReused')}
          </p>
        ) : null}
        {found.map(({ zone, records }) => {
          const deletable = records.filter((r) => r.deletable)
          const selected = deletable.filter((r) => picked.has(keyOf(zone, r)))
          return (
            <section key={zone} aria-label={zone} className="space-y-2">
              <h3 className="font-mono font-medium">{zone}</h3>
              <ul className="space-y-2">
                {records.map((r) => (
                  <li key={keyOf(zone, r)} className="flex items-start gap-2">
                    {r.deletable ? (
                      <Checkbox
                        aria-label={t('select', {
                          name: r.fqdn,
                          type: r.type,
                        })}
                        checked={picked.has(keyOf(zone, r))}
                        onCheckedChange={(v) =>
                          toggle(keyOf(zone, r), v === true)
                        }
                      />
                    ) : null}
                    <p className="min-w-0 font-mono text-xs break-all">
                      {r.fqdn} {r.type} {r.values.join(', ')}
                    </p>
                  </li>
                ))}
              </ul>
              {deletable.length > 0 ? (
                <Button
                  size="sm"
                  variant="destructive"
                  disabled={selected.length === 0}
                  onClick={() => setConfirming({ zone, records: selected })}
                >
                  {t('delete', { count: selected.length })}
                </Button>
              ) : null}
            </section>
          )
        })}
      </CardContent>
      {confirming ? (
        <DeleteLeftoversDialog
          zone={confirming.zone}
          records={confirming.records}
          onClose={() => {
            setConfirming(null)
            setPicked(new Set())
          }}
        />
      ) : null}
    </Card>
  )
}

// ref: 95b5f3932ecf
