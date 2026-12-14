import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { ArrowUpDownGlassIcon, GlobeGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { NativeSelect } from '@/components/ui/native-select'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import {
  dnsRecordsQueryOptions,
  dnsZonesQueryOptions,
} from '../../../queries/dns'
import { useInventoryList } from '../../../queries/cloudflareInventory'
import type { DnsRecordSet } from '../../../types/dns'
import { DeleteRecordDialog } from '../../dns/ConfirmDialogs'
import { ImportExportDialog } from '../../dns/ImportExportDialog'
import { RecordDialog } from '../../dns/RecordDialog'
import { RecordsTable } from '../../dns/RecordsTable'
import { ManagedByChip } from '../ManagedByChip'
import type { CloudflareTabProps } from '../tabRegistry'

type Modal =
  | { kind: 'none' }
  | { kind: 'record'; record?: DnsRecordSet }
  | { kind: 'delete'; record: DnsRecordSet }
  | { kind: 'import' }

function Records({
  zone,
  canWrite,
}: Readonly<{ zone: string; canWrite: boolean }>) {
  const { t } = useTranslation('cloudflareHub')
  const recs = useQuery(dnsRecordsQueryOptions(zone))
  const [modal, setModal] = useState<Modal>({ kind: 'none' })
  const inventory = useInventoryList('dns_records', zone)
  const managedBy = new Map(
    (inventory.data?.items ?? []).map((i) => [
      `${typeof i.data?.type === 'string' ? i.data.type : ''}|${i.name.replace(/\.$/, '').toLowerCase()}`,
      i.managed_by,
    ]),
  )
  const close = () => setModal({ kind: 'none' })
  if (recs.isPending) return <TableSkeleton columnCount={4} />
  if (recs.isError) {
    return (
      <EmptyState
        icon={<GlobeGlassIcon className="size-6" />}
        kind="error"
        title={t('dnsLoadError')}
        description={recs.error.message}
      />
    )
  }
  return (
    <div className="grid gap-3">
      <div className="flex justify-end">
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => setModal({ kind: 'import' })}
        >
          <ArrowUpDownGlassIcon size="1.4em" />
          {t('importExport')}
        </Button>
      </div>
      <RecordsTable
        records={recs.data.records}
        renderExtra={(r) => {
          const by = managedBy.get(
            `${r.type}|${r.name.replace(/\.$/, '').toLowerCase()}`,
          )
          return by ? <ManagedByChip value={by} /> : null
        }}
        onAdd={() => canWrite && setModal({ kind: 'record' })}
        onEdit={(record) => canWrite && setModal({ kind: 'record', record })}
        onDelete={(record) => canWrite && setModal({ kind: 'delete', record })}
      />
      {modal.kind === 'record' ? (
        <RecordDialog
          zone={zone}
          zoneName={recs.data.zone.name}
          caps={recs.data.capabilities}
          record={modal.record}
          onClose={close}
        />
      ) : null}
      {modal.kind === 'delete' ? (
        <DeleteRecordDialog zone={zone} record={modal.record} onClose={close} />
      ) : null}
      {modal.kind === 'import' ? (
        <ImportExportDialog
          zone={zone}
          zoneName={recs.data.zone.name}
          onClose={close}
        />
      ) : null}
    </div>
  )
}

export default function DnsTab({ canWrite }: CloudflareTabProps) {
  const { t } = useTranslation('cloudflareHub')
  const zones = useQuery(dnsZonesQueryOptions())
  const [picked, setPicked] = useState('')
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
  const list = zones.data.zones.filter((z) => z.provider === 'cloudflare')
  if (list.length === 0) {
    return (
      <EmptyState
        icon={<GlobeGlassIcon className="size-6" />}
        title={t('dnsNoZones')}
        description={t('dnsNoZonesBody')}
      />
    )
  }
  const zone = list.some((z) => z.name === picked)
    ? picked
    : (list[0]?.name ?? '')
  return (
    <div className="grid gap-3">
      <label className="flex w-fit items-center gap-2 text-xs text-muted-foreground">
        {t('dnsZone')}
        <NativeSelect
          value={zone}
          onChange={(e) => setPicked(e.target.value)}
          className="font-mono text-sm text-foreground"
        >
          {list.map((z) => (
            <option key={z.id} value={z.name}>
              {z.name}
            </option>
          ))}
        </NativeSelect>
      </label>
      <Records key={zone} zone={zone} canWrite={canWrite} />
    </div>
  )
}

// ref: ddb28ef1828a
