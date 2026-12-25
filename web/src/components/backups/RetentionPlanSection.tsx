import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatSize } from '@/lib/format'
import {
  useStorageRetentionPlan,
  versioningNoteKey,
} from '../../queries/backupTargetStorage'

export function RetentionPlanSection({ targetId }: { targetId: string }) {
  const { t } = useTranslation('backupStorage')
  const plan = useStorageRetentionPlan(targetId)
  const [keep, setKeep] = useState('7')
  const [days, setDays] = useState('0')
  const note = versioningNoteKey(plan.data?.versioning ?? '')
  const valid = Number(keep) >= 1 && Number(days) >= 0

  return (
    <section className="space-y-2">
      <h3 className="text-sm font-medium">{t('fewer.title')}</h3>
      <div className="flex flex-wrap items-end gap-3">
        <div className="space-y-1">
          <Label htmlFor="storage-keep">{t('fewer.keep')}</Label>
          <Input
            id="storage-keep"
            type="number"
            min={1}
            className="w-24"
            value={keep}
            onChange={(e) => setKeep(e.target.value)}
          />
        </div>
        <div className="space-y-1">
          <Label htmlFor="storage-days">{t('fewer.days')}</Label>
          <Input
            id="storage-days"
            type="number"
            min={0}
            className="w-24"
            value={days}
            onChange={(e) => setDays(e.target.value)}
          />
        </div>
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={!valid || plan.isPending}
          onClick={() =>
            plan.mutate({ keep: Number(keep), days: Number(days) })
          }
        >
          {t('fewer.preview')}
        </Button>
      </div>
      <p className="text-sm text-muted-foreground">{t('fewer.rule')}</p>
      <div aria-live="polite" className="space-y-1 text-sm">
        {plan.error ? (
          <p className="text-destructive">{plan.error.message}</p>
        ) : null}
        {plan.data ? (
          <>
            <p>
              {t('fewer.result', {
                count: plan.data.delete_count,
                size: formatSize(plan.data.freed_bytes),
              })}
            </p>
            {note ? <p className="text-tone-warning">{t(note)}</p> : null}
            <ul className="max-h-48 overflow-y-auto">
              {(plan.data.resources ?? []).map((r) => (
                <li
                  key={`${r.kind}/${r.resource}`}
                  className="flex flex-wrap justify-between gap-x-3"
                >
                  <TruncatedText text={r.resource} />
                  <span className="shrink-0 text-muted-foreground">
                    {t('fewer.row', {
                      deleted: r.delete_count,
                      kept: r.keep_count,
                      size: formatSize(r.freed_bytes),
                    })}
                  </span>
                  {r.stays?.restored ? (
                    <span className="w-full text-muted-foreground">
                      {t('fewer.restored', { count: r.stays.restored })}
                    </span>
                  ) : null}
                  {r.stays?.referenced ? (
                    <span className="w-full text-muted-foreground">
                      {t('fewer.referenced', { count: r.stays.referenced })}
                    </span>
                  ) : null}
                </li>
              ))}
            </ul>
            <p className="text-muted-foreground">{t('fewer.applyHint')}</p>
          </>
        ) : null}
      </div>
    </section>
  )
}

// ref: cf126ee6d2bf
