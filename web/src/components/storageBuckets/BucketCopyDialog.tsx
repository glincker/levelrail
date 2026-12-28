import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import {
  useBucketCopy,
  type BucketCopyResponse,
} from '../../queries/bucketCopy'
import { useAllStorageBuckets } from '../../queries/storageBuckets'
import type { StorageBucket } from '../../types/storageBuckets'

function Result({ data }: { data: BucketCopyResponse }) {
  const { t } = useTranslation('storageBuckets')
  const { plan, report } = data
  const issues = report ? [...report.missing, ...report.different] : []
  return (
    <div className="space-y-2">
      {data.warnings.map((w) => (
        <Alert key={w} variant={w === 'target_public' ? 'warning' : 'info'}>
          <AlertDescription>{t(`copy.warning.${w}`)}</AlertDescription>
        </Alert>
      ))}
      <p className="text-sm">
        {report
          ? t('copy.done', {
              copied: report.copied,
              verified: report.verified,
              missing: report.missing_count,
              different: report.different_count,
            })
          : t('copy.plan', {
              missing: plan.missing,
              different: plan.different_size,
              same: plan.same_size,
            })}
      </p>
      {report?.timed_out ? (
        <Alert variant="warning">
          <AlertDescription>{t('copy.timedOut')}</AlertDescription>
        </Alert>
      ) : null}
      {issues.length > 0 ? (
        <ul className="max-h-48 divide-y overflow-y-auto text-xs">
          {issues.map((i) => (
            <li key={i.key} className="flex flex-wrap gap-2 py-1">
              <code className="break-all">{i.key}</code>
              <span className="text-muted-foreground">
                {t(`copy.reason.${i.reason}`, { defaultValue: i.reason })}
              </span>
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  )
}

/** BucketCopyDialog shows the plan first, then copies and reports what matched. */
export function BucketCopyDialog({
  bucket,
  onClose,
}: Readonly<{ bucket: StorageBucket; onClose: () => void }>) {
  const { t } = useTranslation('storageBuckets')
  const buckets = useAllStorageBuckets()
  const copy = useBucketCopy(bucket.id)
  const [to, setTo] = useState('')
  const [overwrite, setOverwrite] = useState(false)
  const targets = (buckets.data ?? []).filter((b) => b.id !== bucket.id)
  const data = copy.data
  // Only an unused plan can be copied: a run changes the target, so it needs a new one.
  const planned = data?.plan_hash !== undefined && !data.report

  return (
    <ModalShell
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      size="md"
      title={t('copy.title', { name: bucket.name })}
    >
      <div className="space-y-3">
        <div className="space-y-1.5">
          <Label htmlFor="bucket-copy-target">{t('copy.target')}</Label>
          <NativeSelect
            id="bucket-copy-target"
            value={to}
            disabled={copy.isPending}
            onChange={(e) => {
              setTo(e.target.value)
              copy.reset()
            }}
          >
            <option value="">{t('copy.choose')}</option>
            {targets.map((b) => (
              <option key={b.id} value={b.id}>
                {b.name}
              </option>
            ))}
          </NativeSelect>
        </div>
        <div className="flex items-center justify-between gap-4">
          <Label htmlFor="bucket-copy-overwrite">{t('copy.overwrite')}</Label>
          <Switch
            id="bucket-copy-overwrite"
            checked={overwrite}
            disabled={copy.isPending}
            onCheckedChange={(v) => {
              setOverwrite(v)
              copy.reset()
            }}
          />
        </div>
        {/* Mounted before the result, so screen readers announce it. */}
        <div role="status">{data ? <Result data={data} /> : null}</div>
        {(copy.error ?? buckets.error) ? (
          <Alert variant="destructive">
            <AlertDescription>
              {(copy.error ?? buckets.error)?.message}
            </AlertDescription>
          </Alert>
        ) : null}
      </div>
      <ModalFooter status={copy.isPending ? t('copy.working') : undefined}>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('copy.close')}
        </Button>
        <Button
          type="button"
          writeAction
          disabled={!to || copy.isPending || data?.report?.complete === true}
          onClick={() => {
            copy.mutate(
              planned
                ? { to, overwrite, dry_run: false, plan_hash: data.plan_hash }
                : { to, overwrite, dry_run: true },
            )
          }}
        >
          {t(planned ? 'copy.run' : 'copy.showPlan')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}

// ref: 0cf404d3b642
