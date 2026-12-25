import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  KVFileError,
  planKVImport,
  rowsToWrite,
  type KVAction,
} from '../../lib/functionKvTransfer'
import {
  KVStoreOff,
  useApplyKVImport,
  useReadKVImport,
} from '../../queries/functionKvTransfer'
import { useRunGuard } from './useRunGuard'

const ACTIONS: KVAction[] = [
  'new',
  'changed',
  'unchanged',
  'tooLarge',
  'refused',
]
const PREVIEW_CHARS = 80

const clip = (s: string) =>
  s.length > PREVIEW_CHARS ? `${s.slice(0, PREVIEW_CHARS)}...` : s

export default function ImportKVDialog({
  name,
  onClose,
}: Readonly<{ name: string; onClose: () => void }>) {
  const { t } = useTranslation('functions')
  const read = useReadKVImport(name)
  const apply = useApplyKVImport(name)
  const [replace, setReplace] = useState(false)
  const busy = apply.isPending
  useRunGuard(busy)

  const source = read.data
  const plan = source
    ? planKVImport(source.entries, source.stored, source.usage, replace)
    : null
  const writes = plan ? rowsToWrite(plan, replace) : []
  const outcome = apply.data

  const readError = () => {
    const err = read.error
    if (err instanceof KVFileError) {
      return t(`transfer.file.${err.problem}`, { key: err.key })
    }
    if (err instanceof KVStoreOff) return t('transfer.storeOff')
    return err?.message
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open && !busy) onClose()
      }}
      keepOpenOnOutsidePress
      size="lg"
      title={t('transfer.importTitle', { name })}
      subtitle={t('transfer.importHelp')}
    >
      <div className="space-y-4">
        <div className="space-y-1.5">
          <Label htmlFor="kv-import-file">{t('transfer.fileLabel')}</Label>
          <Input
            id="kv-import-file"
            type="file"
            accept="application/json,.json"
            disabled={busy || read.isPending || outcome !== undefined}
            onChange={(e) => {
              const file = e.target.files?.[0]
              apply.reset()
              if (file) read.mutate(file)
              else read.reset()
            }}
          />
        </div>
        {read.isPending ? (
          <p role="status" className="text-sm text-muted-foreground">
            {t('transfer.reading')}
          </p>
        ) : null}
        {read.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {readError()}
          </p>
        ) : null}
        {plan && !outcome ? (
          <>
            <p className="text-sm">
              {ACTIONS.map((a) =>
                t(`transfer.count.${a}`, {
                  number: plan.rows.filter((r) => r.action === a).length,
                }),
              ).join(', ')}
            </p>
            {plan.blocked ? (
              <p role="alert" className="text-sm text-destructive">
                {t(`transfer.blocked.${plan.blocked}`, { limit: plan.limit })}
              </p>
            ) : null}
            <div className="flex items-center gap-2">
              <Checkbox
                id="kv-import-replace"
                checked={replace}
                disabled={busy}
                onCheckedChange={(v) => setReplace(v === true)}
              />
              <Label htmlFor="kv-import-replace">{t('transfer.replace')}</Label>
            </div>
            <ul className="max-h-64 space-y-1 overflow-y-auto text-xs">
              {plan.rows
                .filter((r) => r.action !== 'unchanged')
                .map((r) => (
                  <li key={r.entry.key} className="break-all">
                    <span className="font-medium">
                      {t(`transfer.action.${r.action}`)}
                    </span>{' '}
                    <span className="font-mono">{r.entry.key}</span>{' '}
                    <span className="text-muted-foreground">
                      {t('kv.bytes', { count: r.size })}
                    </span>
                    {r.action === 'changed' && r.old ? (
                      <span className="block font-mono text-muted-foreground">
                        {t('transfer.oldValue', { value: clip(r.old.value) })}
                      </span>
                    ) : null}
                  </li>
                ))}
            </ul>
          </>
        ) : null}
        {outcome ? (
          <div className="space-y-2 text-sm" role="status">
            <p>
              {t('transfer.stored', {
                number: outcome.results.filter((r) => r.status === 'stored')
                  .length,
              })}
            </p>
            {outcome.stopped ? (
              <p className="text-destructive">
                {t('transfer.stopped', {
                  number: outcome.notSent,
                  message: outcome.stopped,
                })}
              </p>
            ) : null}
            <ul className="space-y-1 text-xs">
              {outcome.results
                .filter((r) => r.status !== 'stored')
                .map((r) => (
                  <li key={r.key} className="break-all">
                    <span className="font-mono">{r.key}</span>:{' '}
                    {t(`transfer.status.${r.status}`)} {r.reason}
                  </li>
                ))}
            </ul>
          </div>
        ) : null}
      </div>
      <ModalFooter status={busy ? t('transfer.running') : undefined}>
        <Button
          type="button"
          variant="outline"
          disabled={busy}
          onClick={onClose}
        >
          {outcome ? t('transfer.close') : t('kv.cancel')}
        </Button>
        {outcome ? null : (
          <Button
            type="button"
            disabled={busy || writes.length === 0}
            onClick={() => {
              if (plan) apply.mutate({ plan, replace })
            }}
          >
            {t('transfer.apply', { number: writes.length })}
          </Button>
        )}
      </ModalFooter>
    </ModalShell>
  )
}

// ref: aff4bde75aa6
