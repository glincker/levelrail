import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatDateTime } from '@/lib/formatDate'
import { formatSize } from '@/lib/format'
import { labelOf } from '@/lib/labelOf'
import {
  useCleanStorage,
  versioningNoteKey,
  type StorageCleanResult,
  type StorageItem,
} from '../../queries/backupTargetStorage'

export function LeftBehindList({
  targetId,
  targetName,
  versioning,
  items,
}: {
  targetId: string
  targetName: string
  versioning: string
  items: StorageItem[]
}) {
  const { t } = useTranslation('backupStorage')
  const clean = useCleanStorage(targetId)
  const [picked, setPicked] = useState<string[]>([])
  const [plan, setPlan] = useState<StorageCleanResult | null>(null)
  const [done, setDone] = useState<StorageCleanResult | null>(null)
  const [typed, setTyped] = useState('')

  const toggle = (id: string, on: boolean) => {
    setPlan(null)
    setDone(null)
    setPicked((prev) => (on ? [...prev, id] : prev.filter((x) => x !== id)))
  }
  const review = () => {
    clean.mutate(
      { items: picked, dry_run: true },
      {
        onSuccess: (res) => {
          setTyped('')
          setPlan(res)
        },
      },
    )
  }
  const remove = () => {
    if (!plan) return
    clean.mutate(
      {
        items: picked,
        dry_run: false,
        plan_hash: plan.plan_hash,
        confirm: typed,
      },
      {
        onSuccess: (res) => {
          setDone(res)
          setPlan(null)
          setPicked([])
        },
      },
    )
  }

  const reasons: Record<string, string> = {
    no_record: t('reason.no_record'),
    second_copy: t('reason.second_copy'),
    unfinished_upload: t('reason.unfinished_upload'),
    destination_unknown: t('reason.destination_unknown'),
    destination_changed: t('reason.destination_changed'),
    too_new: t('reason.too_new'),
    not_listed: t('reason.not_listed'),
    in_use: t('reason.in_use'),
  }
  const classes: Record<string, string> = {
    upload: t('class.upload'),
    failed_delete: t('class.failed_delete'),
    unknown: t('class.unknown'),
  }

  const note = versioningNoteKey(versioning)
  const removable = items.some((it) => it.removable)

  if (items.length === 0 && !done) {
    return <p className="text-sm text-muted-foreground">{t('nothingLeft')}</p>
  }

  return (
    <div className="space-y-3">
      <ul className="max-h-72 divide-y divide-border overflow-y-auto">
        {items.map((it) => (
          <li key={it.id} className="flex items-start gap-3 py-2">
            {it.removable ? (
              <Checkbox
                aria-label={it.key}
                checked={picked.includes(it.id)}
                onCheckedChange={(on) => toggle(it.id, on === true)}
              />
            ) : null}
            <div className="min-w-0 flex-1 text-sm">
              <TruncatedText text={it.key} className="font-mono text-xs" />
              <p className="text-muted-foreground">
                {labelOf(classes, it.class)} · {formatSize(it.bytes)}
                {it.class !== 'failed_delete' || it.reason !== 'not_listed'
                  ? ` · ${formatDateTime(new Date(it.modified))}`
                  : ''}
                {it.reason ? ` · ${labelOf(reasons, it.reason)}` : ''}
              </p>
              {it.newer_than_records ? (
                <p className="text-tone-warning">{t('importFirst')}</p>
              ) : null}
              {it.error ? (
                <p className="text-tone-warning">
                  {t('deleteFails', { error: it.error })}
                </p>
              ) : null}
            </div>
          </li>
        ))}
      </ul>

      {plan ? (
        <div className="space-y-2 rounded-md border border-border p-3">
          <p className="text-sm">
            {t('planSummary', {
              count: plan.items?.length ?? 0,
              size: formatSize(
                (plan.items ?? []).reduce((sum, it) => sum + it.bytes, 0),
              ),
            })}
          </p>
          {note ? <p className="text-sm text-tone-warning">{t(note)}</p> : null}
          <div className="space-y-1">
            <Label htmlFor="storage-confirm">
              {t('confirmLabel', { name: targetName })}
            </Label>
            <Input
              id="storage-confirm"
              autoComplete="off"
              value={typed}
              onChange={(e) => setTyped(e.target.value)}
            />
          </div>
          <div className="flex gap-2">
            <Button
              type="button"
              variant="destructive"
              size="sm"
              disabled={clean.isPending || typed !== targetName}
              onClick={remove}
            >
              {t('removeNow')}
            </Button>
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => setPlan(null)}
            >
              {t('cancel')}
            </Button>
          </div>
        </div>
      ) : removable ? (
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={picked.length === 0 || clean.isPending}
          onClick={review}
        >
          {t('removeLeftovers', { count: picked.length })}
        </Button>
      ) : null}

      <div aria-live="polite" className="space-y-1 text-sm">
        {clean.error ? (
          <p className="text-destructive">{clean.error.message}</p>
        ) : null}
        {done ? (
          <>
            <p>{t('freed', { size: formatSize(done.freed_bytes) })}</p>
            {(done.outcomes ?? [])
              .filter((o) => o.reason)
              .map((o) => (
                <p key={o.id} className="break-all text-tone-warning">
                  {o.key}: {labelOf(reasons, o.reason ?? '')}
                </p>
              ))}
          </>
        ) : null}
      </div>
    </div>
  )
}

// ref: 3dad20f24e1f
