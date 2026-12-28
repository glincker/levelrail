import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { NativeSelect } from '@/components/ui/native-select'
import { dnsRecordsQueryOptions, dnsZonesQueryOptions } from '../../queries/dns'
import { domainsQueryOptions } from '../../queries/domains'
import { firstFreeHost } from './smartHost'

// SmartHostname offers a free name under a connected DNS zone; renders nothing without one.
export function SmartHostname({
  label,
  value,
  onPick,
}: Readonly<{
  label: string
  value: string
  onPick: (host: string) => void
}>) {
  const { t } = useTranslation('domainAttach')
  const zones = useQuery(dnsZonesQueryOptions())
  const [picked, setPicked] = useState('')
  const list = (zones.data?.zones ?? []).filter((z) => !z.private)
  const zone = list.find((z) => z.name === picked) ?? list[0]
  const zoneName = zone?.name.replace(/\.$/, '') ?? ''
  const records = useQuery({
    ...dnsRecordsQueryOptions(zone?.name ?? ''),
    enabled: Boolean(zone),
    retry: false,
  })
  const domains = useQuery({ ...domainsQueryOptions(), enabled: Boolean(zone) })

  // Availability is only claimed once both lists have answered.
  if (!zone || !records.data || !domains.data) return null
  const host = firstFreeHost(label, zoneName, [
    ...records.data.records.map((r) => r.name),
    ...domains.data.map((d) => d.domain),
    ...value.split(/[\s,]+/),
  ])
  if (!host) return null

  return (
    <div className="flex flex-wrap items-center gap-2 text-xs">
      <span className="text-muted-foreground">{t('smart.suggested')}</span>
      {list.length > 1 ? (
        <NativeSelect
          aria-label={t('smart.zone')}
          value={zone.name}
          onChange={(e) => {
            setPicked(e.target.value)
          }}
        >
          {list.map((z) => (
            <option key={`${z.provider}/${z.id}`} value={z.name}>
              {z.name}
            </option>
          ))}
        </NativeSelect>
      ) : null}
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() => {
          onPick(host)
        }}
      >
        {t('smart.use', { host })}
      </Button>
      <span className="text-muted-foreground">{t('smart.available')}</span>
    </div>
  )
}

// ref: 75f43131eaed
