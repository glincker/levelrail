import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CirclePlusGlassIcon,
  DownloadGlassIcon,
  GlobeGlassIcon,
  SearchGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import {
  fetchDnsExport,
  isDnsUnavailable,
  useDnsRecords,
  useSaveDnsRecord,
  type DnsFormat,
  type DnsRecord,
} from '../../../queries/cloudflareDnsEditor'
import { useCloudflareZones } from '../../../queries/cloudflareZones'
import { DeleteSheet } from '../dns/DeleteSheet'
import { ImportSheet } from '../dns/ImportSheet'
import { RecordSheet } from '../dns/RecordSheet'
import { RecordsTable } from '../dns/RecordsTable'
import type { CloudflareTabProps } from '../tabRegistry'

const ZONE_KEY = 'levelrail.cloudflare.dns.zone'
const CHIPS = ['A', 'AAAA', 'CNAME', 'TXT', 'MX'] as const
type Chip = 'all' | (typeof CHIPS)[number] | 'other'

type Modal =
  | { kind: 'none' }
  | { kind: 'record'; record?: DnsRecord }
  | { kind: 'delete'; record: DnsRecord }
  | { kind: 'import' }

function readZone(): string {
  try {
    return window.localStorage.getItem(ZONE_KEY) ?? ''
  } catch {
    return ''
  }
}

function download(text: string, name: string, mime: string) {
  const url = URL.createObjectURL(new Blob([text], { type: mime }))
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.click()
  URL.revokeObjectURL(url)
}

function matchesChip(type: string, chip: Chip): boolean {
  if (chip === 'all') return true
  if (chip === 'other') return !(CHIPS as readonly string[]).includes(type)
  return type === chip
}

function Records({
  zone,
  zoneName,
  canWrite,
  focusRecord,
  focusQuery,
}: Readonly<{
  zone: string
  zoneName: string
  canWrite: boolean
  focusRecord?: string
  focusQuery?: string
}>) {
  const { t } = useTranslation('cloudflareHub')
  const recs = useDnsRecords(zone)
  const save = useSaveDnsRecord()
  const [modal, setModal] = useState<Modal>({ kind: 'none' })
  const [query, setQuery] = useState(focusQuery ?? '')
  const [chip, setChip] = useState<Chip>('all')
  const items = recs.data?.items
  // A deep link selects its record once, opens its edit sheet and scrolls to it.
  const [opened, setOpened] = useState('')
  const target = focusRecord
    ? items?.find((r) => r.id === focusRecord)
    : undefined
  if (target && opened !== target.id) {
    setOpened(target.id)
    setModal({ kind: 'record', record: target })
  }
  const targetId = target?.id
  useEffect(() => {
    if (!targetId) return
    document
      .getElementById(`dns-rec-${targetId}`)
      ?.scrollIntoView?.({ block: 'center' })
  }, [targetId])
  const shown = useMemo(() => {
    const q = query.trim().toLowerCase()
    return (items ?? []).filter(
      (r) =>
        matchesChip(r.type, chip) &&
        (q === '' ||
          r.name.toLowerCase().includes(q) ||
          r.content.toLowerCase().includes(q)),
    )
  }, [items, query, chip])
  const close = () => setModal({ kind: 'none' })
  const exportAs = (format: DnsFormat) => {
    void fetchDnsExport(zone, format)
      .then((text) =>
        download(
          text,
          `${zoneName}.${format === 'bind' ? 'zone' : 'json'}`,
          format === 'bind' ? 'text/plain' : 'application/json',
        ),
      )
      .catch((e: unknown) =>
        toast.add({
          type: 'error',
          title: e instanceof Error ? e.message : String(e),
        }),
      )
  }
  // A record Levelrail does not own opens its edit sheet, which offers the forced path.
  const toggleProxy = (r: DnsRecord) => {
    save.mutate(
      { zone, id: r.id, body: { proxied: !r.proxied } },
      { onError: () => setModal({ kind: 'record', record: r }) },
    )
  }
  if (recs.isPending) return <TableSkeleton columnCount={4} />
  if (recs.isError) {
    if (isDnsUnavailable(recs.error)) return null
    return (
      <EmptyState
        icon={<GlobeGlassIcon className="size-6" />}
        kind="error"
        title={t('dnsLoadError')}
        description={recs.error.message}
      />
    )
  }
  const chips: Chip[] = ['all', ...CHIPS, 'other']
  return (
    <div className="grid gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <label className="relative min-w-40 flex-1 sm:max-w-xs">
          <span className="sr-only">{t('dnsEd.search')}</span>
          <SearchGlassIcon className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t('dnsEd.search')}
            className="pl-8"
          />
        </label>
        <div
          role="group"
          aria-label={t('dnsEd.filter')}
          className="flex flex-wrap gap-1"
        >
          {chips.map((c) => (
            <button
              key={c}
              type="button"
              aria-pressed={chip === c}
              onClick={() => setChip(c)}
              className={cn(
                'rounded-full px-2.5 py-1 text-xs transition-colors focus-visible:outline-2 focus-visible:outline-ring motion-reduce:transition-none',
                chip === c
                  ? 'bg-foreground text-background'
                  : 'bg-muted text-muted-foreground hover:bg-accent',
              )}
            >
              {c === 'all'
                ? t('dnsEd.all')
                : c === 'other'
                  ? t('dnsEd.other')
                  : c}
            </button>
          ))}
        </div>
        <div className="ml-auto flex flex-wrap gap-1.5">
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => exportAs('bind')}
          >
            <DownloadGlassIcon />
            {t('dnsEd.exportBind')}
          </Button>
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => exportAs('json')}
          >
            <DownloadGlassIcon />
            {t('dnsEd.exportJson')}
          </Button>
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={!canWrite}
            onClick={() => setModal({ kind: 'import' })}
          >
            <UploadGlassIcon />
            {t('dnsEd.import')}
          </Button>
          <Button
            type="button"
            size="sm"
            disabled={!canWrite}
            onClick={() => setModal({ kind: 'record' })}
          >
            <CirclePlusGlassIcon />
            {t('dnsEd.add')}
          </Button>
        </div>
      </div>
      {items?.length === 0 ? (
        <EmptyState
          icon={<GlobeGlassIcon className="size-6" />}
          title={t('dnsEd.empty')}
          description={t('dnsEd.emptyBody')}
        />
      ) : shown.length === 0 ? (
        <p className="py-6 text-center text-sm text-muted-foreground">
          {t('dnsEd.noMatch')}
        </p>
      ) : (
        <RecordsTable
          records={shown}
          canWrite={canWrite}
          onEdit={(record) => setModal({ kind: 'record', record })}
          onDelete={(record) => setModal({ kind: 'delete', record })}
          onToggleProxy={toggleProxy}
          selectedId={focusRecord}
        />
      )}
      {modal.kind === 'record' ? (
        <RecordSheet
          zone={zone}
          zoneName={zoneName}
          record={modal.record}
          onClose={close}
        />
      ) : null}
      {modal.kind === 'delete' ? (
        <DeleteSheet
          zone={zone}
          zoneName={zoneName}
          record={modal.record}
          onClose={close}
        />
      ) : null}
      {modal.kind === 'import' ? (
        <ImportSheet zone={zone} zoneName={zoneName} onClose={close} />
      ) : null}
    </div>
  )
}

export default function DnsTab({ canWrite, focus }: CloudflareTabProps) {
  const { t } = useTranslation('cloudflareHub')
  const zones = useCloudflareZones(true)
  const [picked, setPicked] = useState(readZone)
  if (zones.isPending) return <TableSkeleton columnCount={4} />
  if (zones.isError) {
    return (
      <EmptyState
        icon={<GlobeGlassIcon className="size-6" />}
        kind="error"
        title={t('dnsLoadError')}
        description={zones.error.message}
      />
    )
  }
  const list = zones.data.zones
  const current =
    list.find((z) => z.id === (focus?.zone || picked)) ??
    list.find((z) => z.id === picked) ??
    list[0]
  if (!current) {
    return (
      <EmptyState
        icon={<GlobeGlassIcon className="size-6" />}
        title={t('dnsNoZones')}
        description={t('dnsNoZonesBody')}
      />
    )
  }
  const pick = (id: string) => {
    setPicked(id)
    try {
      window.localStorage.setItem(ZONE_KEY, id)
    } catch {
      // Storage can be blocked; the choice then lasts for this visit only.
    }
  }
  return (
    <div className="grid gap-3">
      <label className="flex w-fit items-center gap-2 text-xs text-muted-foreground">
        {t('dnsZone')}
        <NativeSelect
          value={current.id}
          onChange={(e) => pick(e.target.value)}
          className="font-mono text-sm text-foreground"
        >
          {list.map((z) => (
            <option key={z.id} value={z.id}>
              {z.name}
            </option>
          ))}
        </NativeSelect>
      </label>
      <Records
        key={current.id}
        zone={current.id}
        zoneName={current.name}
        canWrite={canWrite}
        focusRecord={focus?.record}
        focusQuery={focus?.q}
      />
    </div>
  )
}

// ref: ddb28ef1828a
