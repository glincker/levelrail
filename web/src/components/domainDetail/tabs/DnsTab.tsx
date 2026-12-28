import { lazy, Suspense, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ChevronDownGlassIcon,
  ChevronRightGlassIcon,
  CloudGlassIcon,
  PencilGlassIcon,
  SearchGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Input } from '@/components/ui/input'
import { Pagination } from '@/components/ui/pagination'
import { cn } from '@/lib/utils'
import { useCloudflareCan } from '../../../queries/cloudflareGrants'
import {
  isDnsUnavailable,
  isNotManaged,
  useDnsRecords,
  type DnsRecord,
} from '../../../queries/cloudflareDnsEditor'
import type { DomainDetail, DomainDnsRecord } from '../../../types/domainDetail'
import { LoadError } from '../../LoadError'
import { DeleteSheet } from '../../cloudflareHub/dns/DeleteSheet'
import { RecordSheet } from '../../cloudflareHub/dns/RecordSheet'
import {
  TYPE_CHIPS,
  filterRecords,
  groupByName,
  type DnsGroup,
  type TypeChip,
} from '../dnsGroups'
import { CopyValue } from '../parts'

const InlineEdit = lazy(() => import('./InlineRecordEdit'))

const PAGE_SIZE = Number(import.meta.env.VITE_DOMAIN_DNS_PAGE_SIZE || 50)
const TTL_AUTO = 1

type Modal =
  { kind: 'edit'; record: DnsRecord } | { kind: 'delete'; record: DnsRecord }

interface RowActions {
  canWrite: boolean
  editable: (id: string) => boolean
  zone: string
  find: (id: string) => DnsRecord | undefined
  onEdit: (r: DomainDnsRecord) => void
  onDelete: (r: DomainDnsRecord) => void
}

function RecordRow({
  r,
  child,
  actions,
}: Readonly<{
  r: DomainDnsRecord
  child: boolean
  actions: RowActions
}>) {
  const { t } = useTranslation('domainDetail')
  const [editing, setEditing] = useState(false)
  const canEdit = actions.canWrite && actions.editable(r.id)
  const reason = actions.canWrite
    ? t('dns.inline.notEditable')
    : t('dns.inline.noGrant')
  const off = !canEdit
  const full = actions.find(r.id)
  return (
    <>
      <div role="row" className="dd-tr" data-child={child}>
        <span role="cell" className="dd-name">
          {child ? null : <span className="dd-mono">{r.name}</span>}
        </span>
        <span role="cell">
          <Badge variant="muted" className="font-mono">
            {r.type}
          </Badge>
        </span>
        <span role="cell" className="min-w-0">
          <CopyValue value={r.content} />
        </span>
        <span role="cell" className="text-xs">
          {r.ttl === TTL_AUTO ? t('dns.auto') : r.ttl}
        </span>
        <span role="cell">
          <CloudGlassIcon
            className={cn('size-4', r.proxied ? 'dd-cloud-on' : 'opacity-40')}
            aria-label={r.proxied ? t('dns.proxied') : t('dns.dnsOnly')}
            role="img"
          />
        </span>
        <span role="cell" className="dd-cell-flags">
          {r.drift ? <Badge variant="warning">{t('dns.drift')}</Badge> : null}
          <Badge variant="muted">{r.managed_by || r.source}</Badge>
        </span>
        <span role="cell" className="dd-cell-end">
          <button
            type="button"
            className="dd-icon-btn"
            disabled={off}
            aria-label={t('dns.editRow', { name: r.name })}
            aria-expanded={editing}
            title={off ? reason : undefined}
            onClick={() => setEditing((v) => !v)}
          >
            <PencilGlassIcon />
          </button>
          <button
            type="button"
            className="dd-icon-btn"
            disabled={off}
            aria-label={t('dns.deleteRow', { name: r.name })}
            title={off ? reason : undefined}
            onClick={() => actions.onDelete(r)}
          >
            <TrashGlassIcon />
          </button>
        </span>
      </div>
      {editing && full ? (
        <Suspense fallback={null}>
          <InlineEdit
            zone={actions.zone}
            record={full}
            onClose={() => setEditing(false)}
            onFull={() => {
              setEditing(false)
              actions.onEdit(r)
            }}
          />
        </Suspense>
      ) : null}
    </>
  )
}

function GroupRows({
  g,
  actions,
}: Readonly<{ g: DnsGroup; actions: RowActions }>) {
  const { t } = useTranslation('domainDetail')
  const [open, setOpen] = useState(false)
  const first = g.records[0]
  if (!first) return null
  if (g.records.length === 1) {
    return <RecordRow r={first} child={false} actions={actions} />
  }
  const types = [...new Set(g.records.map((r) => r.type))].join(', ')
  return (
    <>
      <div role="row" className="dd-tr">
        <span role="cell" className="dd-name">
          <button
            type="button"
            className="dd-icon-btn"
            aria-expanded={open}
            aria-label={t(open ? 'dns.collapse' : 'dns.expand', {
              name: g.name,
            })}
            onClick={() => setOpen((o) => !o)}
          >
            {open ? <ChevronDownGlassIcon /> : <ChevronRightGlassIcon />}
          </button>
          <span className="dd-mono">{g.name}</span>
        </span>
        <span role="cell">
          <Badge variant="info">
            {t('dns.records', { count: g.records.length })}
          </Badge>
        </span>
        <span role="cell" className="dd-muted dd-mono">
          {types}
        </span>
        <span role="cell" />
        <span role="cell" />
        <span role="cell">
          {g.records.some((r) => r.drift) ? (
            <Badge variant="warning">{t('dns.drift')}</Badge>
          ) : null}
        </span>
        <span role="cell" />
      </div>
      {open
        ? g.records.map((r) => (
            <RecordRow key={r.id} r={r} child actions={actions} />
          ))
        : null}
    </>
  )
}

export default function DnsTab({ d }: Readonly<{ d: DomainDetail }>) {
  const { t } = useTranslation('domainDetail')
  const zone = d.cloudflare?.zone_id ?? ''
  const zoneName = d.cloudflare?.zone ?? d.apex
  const editor = useDnsRecords(zone)
  const canWrite = useCloudflareCan('cloudflare.dns.write', `zone:${zone}`)
  const [query, setQuery] = useState('')
  const [chip, setChip] = useState<TypeChip>('all')
  const [page, setPage] = useState(1)
  const [modal, setModal] = useState<Modal | null>(null)
  const all = useMemo(() => d.dns?.records ?? [], [d.dns])
  const groups = useMemo(
    () => groupByName(filterRecords(all, query, chip)),
    [all, query, chip],
  )
  const pageCount = Math.max(1, Math.ceil(groups.length / PAGE_SIZE))
  const current = Math.min(page, pageCount)
  const visible = groups.slice((current - 1) * PAGE_SIZE, current * PAGE_SIZE)
  const items = editor.data?.items
  const find = (id: string) => items?.find((r) => r.id === id)
  const actions: RowActions = {
    canWrite,
    zone,
    find,
    editable: (id) => find(id) !== undefined,
    onEdit: (r) => {
      const record = find(r.id)
      if (record) setModal({ kind: 'edit', record })
    },
    onDelete: (r) => {
      const record = find(r.id)
      if (record) setModal({ kind: 'delete', record })
    },
  }
  const chips: TypeChip[] = ['all', ...TYPE_CHIPS, 'other']
  return (
    <div className="dd-page">
      <div className="dd-toolbar">
        <label className="relative min-w-40 flex-1 sm:max-w-xs">
          <span className="sr-only">{t('dns.search')}</span>
          <SearchGlassIcon className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            value={query}
            onChange={(e) => {
              setQuery(e.target.value)
              setPage(1)
            }}
            placeholder={t('dns.search')}
            className="pl-8"
          />
        </label>
        <div role="group" aria-label={t('dns.filter')} className="dd-toolbar">
          {chips.map((c) => (
            <button
              key={c}
              type="button"
              className="dd-chipbtn"
              aria-pressed={chip === c}
              onClick={() => {
                setChip(c)
                setPage(1)
              }}
            >
              {c === 'all' ? t('dns.all') : c === 'other' ? t('dns.other') : c}
            </button>
          ))}
        </div>
      </div>
      {editor.isError &&
      !editor.data &&
      !isNotManaged(editor.error) &&
      !isDnsUnavailable(editor.error) ? (
        <LoadError
          title={t('dns.title')}
          error={editor.error}
          onRetry={() => void editor.refetch()}
        />
      ) : null}
      {all.length === 0 ? (
        <p className="dd-muted">{t('dns.empty')}</p>
      ) : groups.length === 0 ? (
        <p className="dd-muted">{t('dns.noMatch')}</p>
      ) : (
        <div role="table" aria-label={t('dns.title')} className="dd-table">
          <div role="row" className="dd-tr dd-th">
            <span role="columnheader">{t('dns.name')}</span>
            <span role="columnheader">{t('dns.type')}</span>
            <span role="columnheader">{t('dns.content')}</span>
            <span role="columnheader">{t('dns.ttl')}</span>
            <span role="columnheader">{t('dns.proxy')}</span>
            <span role="columnheader">{t('dns.flags')}</span>
            <span role="columnheader" className="sr-only">
              {t('dns.actions')}
            </span>
          </div>
          {visible.map((g) => (
            <GroupRows key={g.name} g={g} actions={actions} />
          ))}
        </div>
      )}
      {pageCount > 1 ? (
        <Pagination
          page={current}
          pageCount={pageCount}
          onPageChange={setPage}
        />
      ) : null}
      {modal?.kind === 'edit' ? (
        <RecordSheet
          zone={zone}
          zoneName={zoneName}
          record={modal.record}
          onClose={() => setModal(null)}
        />
      ) : null}
      {modal?.kind === 'delete' ? (
        <DeleteSheet
          zone={zone}
          zoneName={zoneName}
          record={modal.record}
          onClose={() => setModal(null)}
        />
      ) : null}
    </div>
  )
}

// ref: 859c3dc653d1
