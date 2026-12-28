import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import {
  CheckGlassIcon,
  CloudGlassIcon,
  CopyGlassIcon,
  PencilGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { formatNumber } from '@/lib/formatDate'
import { cn } from '@/lib/utils'
import type { DnsRecord } from '../../../queries/cloudflareDnsEditor'
import { ManagedByChip } from '../ManagedByChip'
import { isProxiable } from './dnsValidate'
import { ClipReveal } from '@/components/ui/ClipReveal'
import { TruncatedText } from '../../ui/TruncatedText'

const TTL_AUTO = 1
const COLS =
  'grid grid-cols-[3.5rem_minmax(0,1fr)_auto] items-center gap-x-3 px-3 py-1.5 md:grid-cols-[4rem_minmax(0,1fr)_minmax(0,1.4fr)_4.5rem_2rem_6rem_4.5rem]'

function CopyContent({ value }: Readonly<{ value: string }>) {
  const { t } = useTranslation('cloudflareHub')
  const [done, setDone] = useState(false)
  const copy = () => {
    void copyText(value, () => {
      setDone(true)
      window.setTimeout(() => setDone(false), 1500)
    })
  }
  return (
    <Button
      type="button"
      variant="ghost"
      size="icon-xs"
      aria-label={t('dnsEd.copyContent')}
      onClick={copy}
    >
      {done ? <CheckGlassIcon /> : <CopyGlassIcon />}
    </Button>
  )
}

export function RecordsTable({
  records,
  canWrite,
  onEdit,
  onDelete,
  onToggleProxy,
  selectedId,
  owners,
}: Readonly<{
  selectedId?: string
  // Hostname to the app that serves it, so a record says what it is for.
  owners?: ReadonlyMap<string, string>
  records: DnsRecord[]
  canWrite: boolean
  onEdit: (r: DnsRecord) => void
  onDelete: (r: DnsRecord) => void
  onToggleProxy: (r: DnsRecord) => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  return (
    <div
      role="table"
      aria-label={t('tabs.dns')}
      className="rounded-xl bg-muted/40 p-1.5"
    >
      <div
        role="row"
        className={cn(COLS, 'hidden text-xs text-muted-foreground md:grid')}
      >
        <span role="columnheader">{t('dnsEd.type')}</span>
        <span role="columnheader">{t('dnsEd.name')}</span>
        <span role="columnheader">{t('dnsEd.colContent')}</span>
        <span role="columnheader">{t('dnsEd.ttl')}</span>
        <span role="columnheader">{t('dnsEd.colProxy')}</span>
        <span role="columnheader">{t('dnsEd.colManaged')}</span>
        <span role="columnheader" className="sr-only">
          {t('dnsEd.colActions')}
        </span>
      </div>
      {records.map((r) => (
        <div
          key={r.id}
          id={`dns-rec-${r.id}`}
          role="row"
          aria-selected={r.id === selectedId || undefined}
          className={cn(
            COLS,
            'rounded-lg hover:bg-accent/40',
            r.id === selectedId && 'bg-accent/60',
          )}
        >
          <span role="cell">
            <Badge variant="muted" className="font-mono">
              {r.type}
            </Badge>
          </span>
          <span role="cell" className="min-w-0 truncate font-mono text-sm">
            <ClipReveal text={r.name} />
            {r.name}
            {owners?.has(r.name) ? (
              <TruncatedText
                as={Link}
                tagProps={{
                  to: '/apps/$name',
                  params: { name: owners.get(r.name) ?? '' },
                }}
                text={owners.get(r.name) ?? ''}
                className="block font-sans text-xs text-muted-foreground underline underline-offset-2"
              />
            ) : null}
          </span>
          <span
            role="cell"
            className="col-span-3 flex min-w-0 items-center gap-1 md:col-span-1"
          >
            <span className="min-w-0 truncate font-mono text-xs text-muted-foreground">
              <ClipReveal text={r.content} />
              {r.priority === undefined ? '' : `${r.priority} `}
              {r.content}
            </span>
            <CopyContent value={r.content} />
          </span>
          <span role="cell" className="hidden text-xs md:block">
            {r.ttl === TTL_AUTO ? t('dnsEd.auto') : formatNumber(r.ttl)}
          </span>
          <span role="cell" className="hidden md:block">
            {isProxiable(r.type) ? (
              <Button
                type="button"
                variant="ghost"
                size="icon-xs"
                disabled={!canWrite}
                aria-pressed={r.proxied}
                aria-label={t('dnsEd.toggleProxy', { name: r.name })}
                title={r.proxied ? t('dnsEd.proxiedOn') : t('dnsEd.proxiedOff')}
                onClick={() => onToggleProxy(r)}
              >
                <CloudGlassIcon
                  className={
                    r.proxied ? 'text-tone-warning' : 'text-muted-foreground'
                  }
                />
              </Button>
            ) : null}
          </span>
          <span role="cell" className="hidden md:block">
            {r.managed_by ? <ManagedByChip value={r.managed_by} /> : null}
          </span>
          <span
            role="cell"
            className="col-start-3 row-start-1 flex justify-end gap-0.5 md:col-start-auto md:row-start-auto"
          >
            <Button
              type="button"
              variant="ghost"
              size="icon-xs"
              disabled={!canWrite}
              aria-label={t('dnsEd.editRow', { name: r.name })}
              onClick={() => onEdit(r)}
            >
              <PencilGlassIcon />
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="icon-xs"
              disabled={!canWrite}
              aria-label={t('dnsEd.deleteRow', { name: r.name })}
              onClick={() => onDelete(r)}
            >
              <TrashGlassIcon />
            </Button>
          </span>
        </div>
      ))}
    </div>
  )
}

// ref: d9c3ebcb706d
