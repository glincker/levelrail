import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { formatDateTime } from '@/lib/formatDate'
import { TrashGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { RoleGate } from '@/components/ui/RoleGate'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import {
  useBucketExpiryRules,
  usePreviewBucketExpiry,
  useSaveBucketExpiryRules,
  type BucketExpiryRule,
} from '../../queries/bucketLifecycle'
import { useRunBucketLifecycle } from '../../queries/storageBuckets'
import type { StorageBucket } from '../../types/storageBuckets'
import { randomId } from '../../lib/randomId'

interface Draft {
  key: string
  id: string
  prefix: string
  days: string
  enabled: boolean
}

function toDraft(rule: BucketExpiryRule): Draft {
  return {
    key: rule.id,
    id: rule.id,
    prefix: rule.prefix,
    days: String(rule.expire_after_days),
    enabled: rule.enabled,
  }
}

function toRule(d: Draft): BucketExpiryRule {
  return {
    id: d.id,
    prefix: d.prefix,
    expire_after_days: Number.parseInt(d.days, 10) || 0,
    enabled: d.enabled,
  }
}

/** BucketExpiryRules edits per-prefix expiry rules; save and run unlock only after a preview. */
export function BucketExpiryRules({
  bucket,
}: Readonly<{ bucket: StorageBucket }>) {
  const { t } = useTranslation(['storageBuckets', 'bucketUnfinished'])
  const query = useBucketExpiryRules(bucket.id)
  const save = useSaveBucketExpiryRules(bucket.id)
  const preview = usePreviewBucketExpiry(bucket.id)
  const sweep = useRunBucketLifecycle()
  const [edited, setEdited] = useState<Draft[] | null>(null)
  const [previewed, setPreviewed] = useState('')
  const [running, setRunning] = useState(false)

  const drafts = edited ?? (query.data?.rules ?? []).map(toDraft)
  const rules = drafts.map(toRule)
  const scope = [
    ...rules.filter((r) => r.enabled),
    ...(bucket.lifecycle_days > 0
      ? [{ prefix: '', expire_after_days: bucket.lifecycle_days }]
      : []),
  ]
  const signature = JSON.stringify([rules, bucket.lifecycle_days])
  const seen = previewed === signature && preview.isSuccess
  const valid = rules.every((r) => r.expire_after_days > 0)
  const full = drafts.length >= (query.data?.max_rules ?? 0)
  // Run uses what the server has saved, not the drafts.
  const runnable =
    bucket.lifecycle_days > 0 ||
    (query.data?.rules ?? []).some((r) => r.enabled)

  function change(key: string, patch: Partial<Draft>) {
    setEdited(drafts.map((d) => (d.key === key ? { ...d, ...patch } : d)))
  }

  function fail(title: string, error: Error) {
    toast.add({ title, description: error.message, type: 'error' })
  }

  function doSave() {
    save.mutate(rules, {
      onSuccess: () => {
        setEdited(null)
        setPreviewed('')
        toast.add({ title: t('expiry.saved'), type: 'success' })
      },
      onError: (error) => fail(t('expiry.saveFailed'), error),
    })
  }

  function doRun() {
    sweep.mutate(bucket.id, {
      onSuccess: (res) => {
        setRunning(false)
        setPreviewed('')
        toast.add({
          title: t('settings.swept', { count: res.deleted }),
          type: 'success',
        })
      },
      onError: (error) => fail(t('settings.sweepFailed'), error),
    })
  }

  return (
    <div className="space-y-2 border-t border-border pt-3">
      <p className="text-sm font-medium text-foreground">{t('expiry.title')}</p>
      <p className="text-xs text-muted-foreground">{t('expiry.hint')}</p>
      {query.isError ? (
        <div className="flex flex-wrap items-center gap-2">
          <p role="alert" className="text-sm text-destructive">
            {query.error.message}
          </p>
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={query.isFetching}
            onClick={() => {
              void query.refetch()
            }}
          >
            {t('builtin.retry')}
          </Button>
        </div>
      ) : null}
      {drafts.map((d) => {
        const saved = query.data?.rules?.find((r) => r.id === d.id)
        return (
          <div key={d.key} className="flex flex-wrap items-center gap-2">
            <Input
              className="w-48"
              aria-label={t('expiry.prefix')}
              placeholder={t('expiry.prefix')}
              value={d.prefix}
              onChange={(e) => change(d.key, { prefix: e.target.value })}
            />
            <Input
              className="w-24"
              inputMode="numeric"
              aria-label={t('expiry.days')}
              placeholder={t('expiry.days')}
              value={d.days}
              onChange={(e) => change(d.key, { days: e.target.value })}
            />
            <Switch
              aria-label={t('expiry.enabled')}
              checked={d.enabled}
              onCheckedChange={(enabled) => change(d.key, { enabled })}
            />
            <Button
              type="button"
              size="icon-sm"
              variant="ghost"
              aria-label={t('expiry.remove')}
              onClick={() => setEdited(drafts.filter((x) => x.key !== d.key))}
            >
              <TrashGlassIcon size="1.4em" aria-hidden="true" />
            </Button>
            {saved?.last_ran_at ? (
              <p className="w-full text-xs text-muted-foreground">
                {t('expiry.lastRan', {
                  when: formatDateTime(saved.last_ran_at),
                })}
              </p>
            ) : null}
            {saved?.last_error ? (
              <p role="alert" className="w-full text-xs text-destructive">
                {t('expiry.lastError', { error: saved.last_error })}
              </p>
            ) : null}
          </div>
        )
      })}
      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={!query.isSuccess || full}
          onClick={() =>
            setEdited([
              ...drafts,
              {
                key: randomId(),
                id: '',
                prefix: '',
                days: '',
                enabled: true,
              },
            ])
          }
        >
          {t('expiry.add')}
        </Button>
        <RoleGate ability="read:sensitive">
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={!query.isSuccess || !valid || preview.isPending}
            onClick={() => {
              setPreviewed(signature)
              preview.mutate(scope, {
                onError: (error) => fail(t('expiry.previewFailed'), error),
              })
            }}
          >
            {preview.isPending ? t('expiry.previewing') : t('expiry.preview')}
          </Button>
        </RoleGate>
        <RoleGate ability="write">
          <Button
            type="button"
            size="sm"
            disabled={!seen || edited === null || save.isPending}
            onClick={doSave}
          >
            {t('expiry.save')}
          </Button>
        </RoleGate>
        {runnable ? (
          <RoleGate ability="write">
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={!seen || edited !== null || sweep.isPending}
              onClick={() => setRunning(true)}
            >
              {t('settings.sweep')}
            </Button>
          </RoleGate>
        ) : null}
      </div>
      {seen ? (
        <div className="space-y-1 text-xs text-muted-foreground" role="status">
          <p>
            {preview.data.matches.length === 0
              ? t('expiry.none')
              : t('expiry.matches', { count: preview.data.matches.length })}
            {preview.data.truncated ? ` ${t('expiry.truncated')}` : ''}
          </p>
          <ul className="max-h-40 overflow-y-auto font-mono break-all">
            {preview.data.matches.map((m) => (
              <li key={m.key}>{m.key}</li>
            ))}
          </ul>
        </div>
      ) : null}
      <ConfirmDialog
        open={running}
        onOpenChange={setRunning}
        title={t('expiry.runTitle', { name: bucket.name })}
        description={
          bucket.lifecycle_days > 0
            ? t(
                (query.data?.rules ?? []).some((r) => r.enabled)
                  ? 'bucketUnfinished:runBothBody'
                  : 'expiry.runBody',
                { days: bucket.lifecycle_days },
              )
            : t('expiry.runRulesBody')
        }
        tone="destructive"
        confirmLabel={t('settings.sweep')}
        pendingLabel={t('settings.sweeping')}
        pending={sweep.isPending}
        onConfirm={doRun}
      />
    </div>
  )
}

// ref: d7ffbed69b2d
