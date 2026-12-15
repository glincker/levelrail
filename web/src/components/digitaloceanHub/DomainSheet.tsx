import { useState, type FormEvent } from 'react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { Pagination } from '@/components/ui/pagination'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import {
  DO_DEFAULT_TTL,
  DO_PAGE_SIZE,
  recordDeleteReq,
  recordSaveReq,
  useDoInventory,
  type DoItem,
  type DoRecord,
} from '@/queries/digitaloceanHub'
import { DoWriteFlow } from './DoWriteFlow'
import { toInt, useDoT } from './doFormat'
import { RecordDiff } from './planDiff'

const TYPES = ['A', 'AAAA', 'CNAME', 'MX', 'TXT', 'NS', 'SRV', 'CAA'] as const
const NUMBERS = ['priority', 'port', 'weight', 'flags'] as const
// Which optional fields each record type needs, so the form stays one short row.
const EXTRA: Record<string, readonly (typeof NUMBERS)[number][]> = {
  MX: ['priority'],
  SRV: ['priority', 'port', 'weight'],
  CAA: ['flags'],
}

interface Draft {
  id?: string
  type: string
  name: string
  data: string
  ttl: string
  priority: string
  port: string
  weight: string
  flags: string
  tag: string
}

const blank = (): Draft => ({
  type: 'A',
  name: '@',
  data: '',
  ttl: String(DO_DEFAULT_TTL),
  priority: '',
  port: '',
  weight: '',
  flags: '',
  tag: '',
})

const draftOf = (it: DoItem): Draft => {
  const a = it.attrs ?? {}
  return {
    id: it.id,
    type: a.type ?? 'A',
    name: it.name,
    data: a.data ?? '',
    ttl: a.ttl ?? '',
    priority: a.priority ?? '',
    port: a.port ?? '',
    weight: a.weight ?? '',
    flags: a.flags ?? '',
    tag: a.tag ?? '',
  }
}

function toRecord(d: Draft): DoRecord {
  const extra = EXTRA[d.type] ?? []
  const rec: DoRecord = {
    id: d.id,
    type: d.type,
    name: d.name.trim(),
    data: d.data.trim(),
    ttl: toInt(d.ttl),
  }
  for (const k of NUMBERS) if (extra.includes(k)) rec[k] = toInt(d[k])
  if (d.type === 'CAA') rec.tag = d.tag.trim()
  return rec
}

type Op =
  { kind: 'save'; rec: DoRecord } | { kind: 'delete'; id: string; name: string }

export function DomainSheet({
  item,
  onClose,
}: Readonly<{ item: DoItem; onClose: () => void }>) {
  const t = useDoT()
  const domain = item.name
  const [page, setPage] = useState(1)
  const [draft, setDraft] = useState<Draft>(blank)
  const [op, setOp] = useState<Op | null>(null)
  const q = useDoInventory(
    'domain_records',
    DO_PAGE_SIZE,
    (page - 1) * DO_PAGE_SIZE,
    domain,
  )
  const busy = op !== null
  const extra = EXTRA[draft.type] ?? []
  const set = (patch: Partial<Draft>) => setDraft((d) => ({ ...d, ...patch }))

  const submit = (e: FormEvent) => {
    e.preventDefault()
    setOp({ kind: 'save', rec: toRecord(draft) })
  }
  const done = () => {
    setOp(null)
    setDraft(blank())
  }

  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="sm:max-w-2xl">
        <SheetHeader>
          <SheetTitle className="font-mono">{domain}</SheetTitle>
          <SheetDescription>{t('domain.description')}</SheetDescription>
        </SheetHeader>
        <div className="grid gap-3 px-4 pb-4">
          {q.isPending ? (
            <p className="text-xs text-muted-foreground" aria-live="polite">
              {t('plan.checking')}
            </p>
          ) : q.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {q.error.message}
            </p>
          ) : q.data.items.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('domain.empty')}</p>
          ) : (
            <ul aria-label={t('domain.records')} className="grid gap-1">
              {q.data.items.map((r) => (
                <li
                  key={r.id}
                  className="flex items-center justify-between gap-2 rounded-md border border-border px-2 py-1 text-xs"
                >
                  <span className="min-w-0 truncate font-mono">
                    <span className="text-muted-foreground">
                      {r.attrs?.type}
                    </span>{' '}
                    {r.name} {r.attrs?.data}
                  </span>
                  <span className="flex shrink-0 items-center gap-1">
                    <span className="text-muted-foreground">
                      {r.attrs?.ttl}s
                    </span>
                    <Button
                      type="button"
                      size="xs"
                      variant="ghost"
                      disabled={busy}
                      onClick={() => setDraft(draftOf(r))}
                    >
                      {t('domain.edit')}
                    </Button>
                    <Button
                      type="button"
                      size="xs"
                      variant="ghost"
                      disabled={busy}
                      onClick={() =>
                        setOp({ kind: 'delete', id: r.id, name: r.name })
                      }
                    >
                      {t('domain.delete')}
                    </Button>
                  </span>
                </li>
              ))}
            </ul>
          )}
          {q.data && q.data.total > DO_PAGE_SIZE ? (
            <Pagination
              page={page}
              pageCount={Math.ceil(q.data.total / DO_PAGE_SIZE)}
              onPageChange={setPage}
            />
          ) : null}
          <form
            onSubmit={submit}
            aria-label={
              draft.id ? t('domain.editRecord') : t('domain.addRecord')
            }
            className="flex flex-wrap items-end gap-2"
          >
            <label className="grid gap-1 text-xs text-muted-foreground">
              {t('record.type')}
              <NativeSelect
                value={draft.type}
                disabled={busy || draft.id !== undefined}
                onChange={(e) => set({ type: e.target.value })}
                className="h-8"
              >
                {TYPES.map((x) => (
                  <option key={x} value={x}>
                    {x}
                  </option>
                ))}
              </NativeSelect>
            </label>
            <label className="grid w-28 gap-1 text-xs text-muted-foreground">
              {t('record.name')}
              <Input
                value={draft.name}
                disabled={busy}
                spellCheck={false}
                onChange={(e) => set({ name: e.target.value })}
                className="h-8 font-mono text-sm"
              />
            </label>
            <label className="grid min-w-40 flex-1 gap-1 text-xs text-muted-foreground">
              {t('record.data')}
              <Input
                value={draft.data}
                disabled={busy}
                spellCheck={false}
                onChange={(e) => set({ data: e.target.value })}
                className="h-8 font-mono text-sm"
              />
            </label>
            <label className="grid w-20 gap-1 text-xs text-muted-foreground">
              {t('record.ttl')}
              <Input
                value={draft.ttl}
                inputMode="numeric"
                disabled={busy}
                onChange={(e) => set({ ttl: e.target.value })}
                className="h-8 text-sm"
              />
            </label>
            {extra.map((k) => (
              <label
                key={k}
                className="grid w-20 gap-1 text-xs text-muted-foreground"
              >
                {t(`record.${k}`)}
                <Input
                  value={draft[k]}
                  inputMode="numeric"
                  disabled={busy}
                  onChange={(e) => set({ [k]: e.target.value })}
                  className="h-8 text-sm"
                />
              </label>
            ))}
            {draft.type === 'CAA' ? (
              <label className="grid w-24 gap-1 text-xs text-muted-foreground">
                {t('record.tag')}
                <Input
                  value={draft.tag}
                  disabled={busy}
                  spellCheck={false}
                  onChange={(e) => set({ tag: e.target.value })}
                  className="h-8 text-sm"
                />
              </label>
            ) : null}
            <Button
              type="submit"
              size="sm"
              variant="outline"
              disabled={busy || !draft.name.trim() || !draft.data.trim()}
            >
              {t('domain.preview')}
            </Button>
            {draft.id ? (
              <Button
                type="button"
                size="sm"
                variant="ghost"
                disabled={busy}
                onClick={() => setDraft(blank())}
              >
                {t('domain.cancelEdit')}
              </Button>
            ) : null}
          </form>
          {op ? (
            op.kind === 'save' ? (
              <DoWriteFlow
                req={recordSaveReq(domain, op.rec)}
                applyLabel={
                  op.rec.id ? t('domain.applyUpdate') : t('domain.applyCreate')
                }
                diff={(p) => <RecordDiff plan={p} t={t} />}
                onClose={done}
              />
            ) : (
              <DoWriteFlow
                req={recordDeleteReq(domain, op.id)}
                applyLabel={t('domain.applyDelete')}
                destructive
                diff={(p) => <RecordDiff plan={p} t={t} />}
                onClose={done}
              />
            )
          ) : null}
        </div>
      </SheetContent>
    </Sheet>
  )
}

// ref: fbbfd042383a
