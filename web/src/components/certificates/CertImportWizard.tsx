import { useRef, useState, type DragEvent } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  FolderGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { cn } from '@/lib/utils'
import {
  useSaveOwnCert,
  useValidateOwnCert,
  type OwnCertValidation,
} from '../../queries/tlsLibrary'
import { HEALTH_TONE } from './certHealth'
import { filesFromDrop } from './certImportFiles'
import {
  pairCertFiles,
  type ImportProposal,
  type PairResult,
} from './certImportPair'
import { parseCertBytes, type ParsedFile } from './certImportParse'
import { ExpiryRing } from './CertRowParts'
import { formatDay } from './trustedCaDates'
import { ClipReveal } from '@/components/ui/ClipReveal'

type RowState = 'idle' | 'checking' | 'saving' | 'done' | 'failed'

interface Row {
  proposal: ImportProposal
  name: string
  selected: boolean
  state: RowState
  report?: OwnCertValidation
  message?: string
}

const toRows = (found: PairResult): Row[] =>
  found.proposals.map((proposal) => ({
    proposal,
    name: proposal.name,
    selected: proposal.keyMatched,
    state: 'idle',
  }))

function Yes({ ok, label }: { ok: boolean; label: string }) {
  const Icon = ok ? CircleCheckGlassIcon : CircleAlertGlassIcon
  return (
    <span
      className={cn(
        'inline-flex items-center gap-1 text-xs',
        ok ? 'text-tone-success' : 'text-tone-warning',
      )}
    >
      <Icon size="1em" aria-hidden="true" />
      {label}
    </span>
  )
}

function Picker({ onFiles }: { onFiles: (files: File[]) => void }) {
  const { t } = useTranslation('certImport')
  const [over, setOver] = useState(false)
  const filesRef = useRef<HTMLInputElement>(null)
  const dirRef = useRef<HTMLInputElement | null>(null)
  const drop = (e: DragEvent<HTMLDivElement>) => {
    e.preventDefault()
    setOver(false)
    void filesFromDrop(e.dataTransfer).then(onFiles)
  }
  return (
    <div
      onDragOver={(e) => {
        e.preventDefault()
        setOver(true)
      }}
      onDragLeave={() => {
        setOver(false)
      }}
      onDrop={drop}
      className={cn(
        'flex flex-col items-center gap-2 rounded-lg border-2 border-dashed px-4 py-6 text-center transition-colors motion-reduce:transition-none',
        over ? 'border-state-accent bg-state-selected' : 'border-border',
      )}
    >
      <UploadGlassIcon
        size="1.5em"
        aria-hidden="true"
        className="text-muted-foreground"
      />
      <p className="text-sm font-medium">{t('drop.title')}</p>
      <p className="text-xs text-muted-foreground">{t('drop.hint')}</p>
      <div className="flex flex-wrap justify-center gap-2">
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => dirRef.current?.click()}
        >
          <FolderGlassIcon size="1.1em" aria-hidden="true" />
          {t('drop.folder')}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => filesRef.current?.click()}
        >
          {t('drop.files')}
        </Button>
      </div>
      <input
        ref={filesRef}
        type="file"
        multiple
        aria-label={t('drop.files')}
        className="sr-only"
        tabIndex={-1}
        onChange={(e) => {
          onFiles(Array.from(e.target.files ?? []))
          e.target.value = ''
        }}
      />
      <input
        ref={(el) => {
          dirRef.current = el
          // webkitdirectory is not in the DOM typings, so set it as an attribute.
          el?.setAttribute('webkitdirectory', '')
        }}
        type="file"
        aria-label={t('drop.folder')}
        className="sr-only"
        tabIndex={-1}
        onChange={(e) => {
          onFiles(Array.from(e.target.files ?? []))
          e.target.value = ''
        }}
      />
    </div>
  )
}

function Review({
  found,
  onClose,
}: {
  found: PairResult
  onClose: () => void
}) {
  const { t, i18n } = useTranslation('certImport')
  const { t: tc } = useTranslation('ownCerts')
  const validate = useValidateOwnCert()
  const save = useSaveOwnCert()
  const [rows, setRows] = useState<Row[]>(() => toRows(found))
  const [busy, setBusy] = useState(false)
  const patch = (id: string, next: Partial<Row>) => {
    setRows((all) =>
      all.map((r) => (r.proposal.id === id ? { ...r, ...next } : r)),
    )
  }
  const chosen = rows.filter(
    (r) => r.selected && r.proposal.keyMatched && r.state !== 'done',
  )
  const done = rows.filter((r) => r.state === 'done').length
  const failed = rows.filter((r) => r.state === 'failed').length
  const wording = (e: unknown) => (e instanceof Error ? e.message : t('failed'))

  const run = async (mode: 'check' | 'import') => {
    setBusy(true)
    for (const r of chosen) {
      const vars = {
        name: r.name.trim() || r.proposal.name,
        cert: r.proposal.cert,
        key: r.proposal.key,
        chain: r.proposal.chain,
      }
      patch(r.proposal.id, {
        state: mode === 'check' ? 'checking' : 'saving',
        message: undefined,
      })
      try {
        if (mode === 'check') {
          const report = await validate.mutateAsync(vars)
          patch(r.proposal.id, { state: 'idle', report })
        } else {
          await save.mutateAsync(vars)
          patch(r.proposal.id, { state: 'done' })
        }
      } catch (e) {
        patch(r.proposal.id, { state: 'failed', message: wording(e) })
      }
    }
    setBusy(false)
  }

  if (rows.length === 0) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        {t('none')}
      </p>
    )
  }
  return (
    <div className="space-y-3">
      <Table aria-label={t('table')}>
        <TableHeader>
          <TableRow>
            <TableHead className="w-8">
              <span className="sr-only">{t('col.use')}</span>
            </TableHead>
            <TableHead>{t('col.name')}</TableHead>
            <TableHead>{t('col.covers')}</TableHead>
            <TableHead>{t('col.expires')}</TableHead>
            <TableHead>{t('col.key')}</TableHead>
            <TableHead>{t('col.chain')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((r) => {
            const p = r.proposal
            const rep = r.report?.report
            return (
              <TableRow key={p.id}>
                <TableCell>
                  <Checkbox
                    aria-label={t('use', { name: r.name })}
                    checked={r.selected && p.keyMatched}
                    disabled={!p.keyMatched || r.state === 'done' || busy}
                    onCheckedChange={(v) => {
                      patch(p.id, { selected: v })
                    }}
                  />
                </TableCell>
                <TableCell className="min-w-40 align-top">
                  <Input
                    aria-label={t('rename', { name: p.name })}
                    value={r.name}
                    disabled={r.state === 'done' || busy}
                    onChange={(e) => {
                      patch(p.id, { name: e.target.value })
                    }}
                  />
                  {r.state === 'done' ? (
                    <p className="mt-1 text-xs text-tone-success">
                      {t('imported')}
                    </p>
                  ) : null}
                  {r.state === 'failed' || (rep?.errors?.length ?? 0) > 0 ? (
                    <p role="alert" className="mt-1 text-xs text-tone-danger">
                      {r.message ?? rep?.errors?.[0]}
                    </p>
                  ) : null}
                  {p.hints.map((h) => (
                    <p key={h} className="mt-1 text-xs text-muted-foreground">
                      {t(`hint.${h}`)}
                    </p>
                  ))}
                </TableCell>
                <TableCell className="max-w-48 truncate text-xs">
                  <ClipReveal text={p.names.join(', ')} />
                  {p.names.slice(0, 3).join(', ')}
                  {p.names.length > 3 ? ` +${String(p.names.length - 3)}` : ''}
                </TableCell>
                <TableCell className="whitespace-nowrap text-xs">
                  {rep ? (
                    <ExpiryRing
                      notAfter={rep.not_after}
                      days={rep.expired ? -1 : rep.days_left}
                      tone={
                        rep.expired
                          ? HEALTH_TONE.expired
                          : r.report?.valid
                            ? HEALTH_TONE.healthy
                            : HEALTH_TONE.expiring
                      }
                      label={
                        rep.expired
                          ? tc('expired')
                          : tc('daysLeft', { count: rep.days_left })
                      }
                    />
                  ) : (
                    formatDay(p.notAfter, i18n.language)
                  )}
                </TableCell>
                <TableCell>
                  <Yes
                    ok={p.keyMatched}
                    label={p.keyMatched ? t('yes') : t('no')}
                  />
                </TableCell>
                <TableCell>
                  <Yes
                    ok={p.chainComplete}
                    label={p.chainComplete ? t('yes') : t('no')}
                  />
                </TableCell>
              </TableRow>
            )
          })}
        </TableBody>
      </Table>
      {found.loneKeys.length > 0 ? (
        <p role="status" className="text-xs text-tone-warning">
          {t('loneKeys', { count: found.loneKeys.length })}
        </p>
      ) : null}
      {found.problems.length > 0 ? (
        <ul className="space-y-0.5 text-xs text-muted-foreground">
          {found.problems.map((p, i) => (
            <li key={`${p.file}-${String(i)}`}>
              {t(`problem.${p.code}`, { file: p.file })}
            </li>
          ))}
        </ul>
      ) : null}
      {done + failed > 0 ? (
        <p role="status" className="text-sm">
          {t('summary', { ok: done, failed })}
        </p>
      ) : null}
      <DialogFooter>
        <Button type="button" variant="ghost" onClick={onClose}>
          {t('close')}
        </Button>
        <Button
          type="button"
          variant="outline"
          disabled={busy || chosen.length === 0}
          onClick={() => void run('check')}
        >
          {t('validateAll')}
        </Button>
        <Button
          type="button"
          disabled={busy || chosen.length === 0}
          onClick={() => void run('import')}
        >
          {busy
            ? t('importing', {
                done: done + failed,
                total: done + failed + chosen.length,
              })
            : t('importN', { count: chosen.length })}
        </Button>
      </DialogFooter>
    </div>
  )
}

/** Drop a folder or many mixed files, review proposed certificates, import them one by one. */
export function CertImportWizard({
  open,
  onOpenChange,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation('certImport')
  const [found, setFound] = useState<PairResult | null>(null)
  const [reading, setReading] = useState(false)
  const readAll = async (files: File[]) => {
    setReading(true)
    const parsed: ParsedFile[] = []
    for (const f of files) {
      parsed.push(parseCertBytes(f.name, new Uint8Array(await f.arrayBuffer())))
    }
    setFound(pairCertFiles(parsed))
    setReading(false)
  }
  const close = (next: boolean) => {
    // Dropping the state is what forgets the keys.
    if (!next) setFound(null)
    onOpenChange(next)
  }
  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-4xl">
        <DialogHeader>
          <DialogTitle>{t('title')}</DialogTitle>
          <DialogDescription>{t('description')}</DialogDescription>
        </DialogHeader>
        {found ? (
          <Review
            found={found}
            onClose={() => {
              close(false)
            }}
          />
        ) : (
          <>
            <Picker onFiles={(f) => void readAll(f)} />
            {reading ? (
              <p role="status" className="text-xs text-muted-foreground">
                {t('reading')}
              </p>
            ) : null}
          </>
        )}
      </DialogContent>
    </Dialog>
  )
}

// ref: 4eacc4e7450b
