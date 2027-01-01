import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Field, FieldHint, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { useDiscardConfirm } from '@/hooks/useUnsavedGuard'
import {
  useRetentionPreview,
  useSetVolumeBackupPolicy,
  useVolumeBackupPolicy,
} from '../../queries/backupProtection'
import { formatBytes } from '../../lib/format'
import type { VolumeBackupPolicy } from '../../types/backupProtection'
import { BackupRecipeCard } from './BackupRecipeCard'
import { withRecipe } from './backupRecipe'
import { VolumeExcludesField } from './VolumeExcludesField'
import { parseExcludes } from './volumeExcludes'

function toCount(value: string): number {
  const n = Number.parseInt(value, 10)
  return Number.isNaN(n) || n < 0 ? 0 : n
}

const PREVIEW_DEBOUNCE_MS = 400

function RetentionPreviewList({
  app,
  volume,
  counts,
}: {
  app: string
  volume: string
  counts: { daily: number; weekly: number; monthly: number }
}) {
  const { t } = useTranslation('backups')
  const { daily, weekly, monthly } = counts
  const [debounced, setDebounced] = useState(counts)
  useEffect(() => {
    const id = setTimeout(() => {
      setDebounced({ daily, weekly, monthly })
    }, PREVIEW_DEBOUNCE_MS)
    return () => {
      clearTimeout(id)
    }
  }, [daily, weekly, monthly])
  const preview = useRetentionPreview(app, volume, debounced)
  const data = preview.data
  if (!data) return null
  return (
    <div className="rounded-md border border-border px-3 py-2 text-sm">
      <p>
        {t('policy.preview.summary', {
          count: data.delete_count,
          size: formatBytes(data.freed_bytes),
        })}
      </p>
      <ul className="mt-2 max-h-48 space-y-1 overflow-y-auto text-xs">
        {data.items.map((it) => (
          <li key={it.id} className="flex justify-between gap-2">
            <span className="font-mono">{it.at}</span>
            <span className="text-muted-foreground">
              {it.action === 'delete'
                ? t('policy.preview.delete')
                : t('policy.preview.keep', {
                    why: (it.reasons ?? []).join(', '),
                  })}
            </span>
          </li>
        ))}
      </ul>
    </div>
  )
}

function PolicyForm({
  app,
  volume,
  initial,
  onDone,
  onDirtyChange,
}: {
  app: string
  volume: string
  initial: VolumePolicyDraft
  onDone: () => void
  onDirtyChange: (dirty: boolean) => void
}) {
  const { t } = useTranslation('backups')
  const save = useSetVolumeBackupPolicy(app, volume)
  const [daily, setDaily] = useState(String(initial.retain_daily))
  const [weekly, setWeekly] = useState(String(initial.retain_weekly))
  const [monthly, setMonthly] = useState(String(initial.retain_monthly))
  const [preHook, setPreHook] = useState(initial.pre_hook)
  const [postHook, setPostHook] = useState(initial.post_hook)
  const [excludes, setExcludes] = useState((initial.excludes ?? []).join('\n'))
  const [pause, setPause] = useState(initial.quiesce === 'pause')

  const dirty =
    daily !== String(initial.retain_daily) ||
    weekly !== String(initial.retain_weekly) ||
    monthly !== String(initial.retain_monthly) ||
    preHook !== initial.pre_hook ||
    postHook !== initial.post_hook ||
    excludes !== (initial.excludes ?? []).join('\n') ||
    pause !== (initial.quiesce === 'pause')
  useEffect(() => {
    onDirtyChange(dirty)
    return () => {
      onDirtyChange(false)
    }
  }, [dirty, onDirtyChange])

  function submit() {
    save.mutate(
      {
        service_name: app,
        volume_name: volume,
        retain_daily: toCount(daily),
        retain_weekly: toCount(weekly),
        retain_monthly: toCount(monthly),
        pre_hook: preHook,
        post_hook: postHook,
        quiesce: pause ? 'pause' : '',
        excludes: parseExcludes(excludes),
      },
      {
        onSuccess: () => {
          toast.add({ title: t('policy.saved'), type: 'success' })
          onDone()
        },
        onError: (err) => {
          toast.add({
            title: t('policy.failed'),
            description: err.message,
            type: 'error',
          })
        },
      },
    )
  }

  return (
    <>
      {initial.recipe ? (
        <BackupRecipeCard
          recipe={initial.recipe}
          onUse={(recipe) => {
            const next = withRecipe(
              { excludes: parseExcludes(excludes), preHook, postHook, pause },
              recipe,
            )
            setExcludes(next.excludes.join('\n'))
            setPreHook(next.preHook)
            setPostHook(next.postHook)
            setPause(next.pause)
          }}
        />
      ) : null}
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
        {(
          [
            ['daily', daily, setDaily],
            ['weekly', weekly, setWeekly],
            ['monthly', monthly, setMonthly],
          ] as const
        ).map(([key, value, set]) => (
          <Field key={key}>
            <FieldLabel htmlFor={`policy-${key}`}>
              {t(`policy.${key}`)}
            </FieldLabel>
            <Input
              id={`policy-${key}`}
              type="number"
              min={0}
              inputMode="numeric"
              value={value}
              onChange={(e) => {
                set(e.target.value)
              }}
            />
          </Field>
        ))}
      </div>
      <FieldHint>{t('policy.retentionHint')}</FieldHint>
      <RetentionPreviewList
        app={app}
        volume={volume}
        counts={{
          daily: toCount(daily),
          weekly: toCount(weekly),
          monthly: toCount(monthly),
        }}
      />
      <VolumeExcludesField
        app={app}
        volume={volume}
        value={excludes}
        onChange={setExcludes}
      />
      {initial.hooks_hidden ? (
        <FieldHint>{t('policy.hooksHidden')}</FieldHint>
      ) : null}
      <Field>
        <FieldLabel htmlFor="policy-pre">{t('policy.preHook')}</FieldLabel>
        <Input
          id="policy-pre"
          className="font-mono"
          autoComplete="off"
          spellCheck={false}
          value={preHook}
          onChange={(e) => {
            setPreHook(e.target.value)
          }}
        />
        <FieldHint>{t('policy.preHookHint')}</FieldHint>
      </Field>
      <Field>
        <FieldLabel htmlFor="policy-post">{t('policy.postHook')}</FieldLabel>
        <Input
          id="policy-post"
          className="font-mono"
          autoComplete="off"
          spellCheck={false}
          value={postHook}
          onChange={(e) => {
            setPostHook(e.target.value)
          }}
        />
      </Field>
      <div className="flex items-start gap-3">
        <Switch
          id="policy-pause"
          checked={pause}
          onCheckedChange={setPause}
          aria-describedby="policy-pause-hint"
        />
        <div className="space-y-1">
          <FieldLabel htmlFor="policy-pause">{t('policy.pause')}</FieldLabel>
          <p id="policy-pause-hint" className="text-xs text-muted-foreground">
            {t('policy.pauseHint')}
          </p>
        </div>
      </div>
      <ModalFooter>
        <Button type="button" disabled={save.isPending} onClick={submit}>
          {t('policy.save')}
        </Button>
      </ModalFooter>
    </>
  )
}

type VolumePolicyDraft = Omit<
  VolumeBackupPolicy,
  'service_name' | 'volume_name'
>

/** VolumePolicyDialog edits a volume's retention counts and backup hooks. */
export function VolumePolicyDialog({
  app,
  volume,
  open,
  onOpenChange,
}: {
  app: string
  volume: string
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation('backups')
  const policy = useVolumeBackupPolicy(app, volume, open)
  const [dirty, setDirty] = useState(false)
  const discard = useDiscardConfirm(dirty, () => {
    onOpenChange(false)
  })

  return (
    <ModalShell
      open={open}
      onOpenChange={(next) => {
        if (next) onOpenChange(next)
        else discard.requestClose()
      }}
      size="md"
      title={t('policy.title', { app, volume })}
      subtitle={t('policy.description')}
      focusBody
    >
      <div className="grid gap-4">
        {policy.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {t('policy.loadFailed', { error: policy.error.message })}
          </p>
        ) : policy.data ? (
          <PolicyForm
            // Keyed on the values, so a refetch of the same policy keeps the edits.
            key={JSON.stringify(policy.data)}
            onDirtyChange={setDirty}
            app={app}
            volume={volume}
            initial={policy.data}
            onDone={() => {
              onOpenChange(false)
            }}
          />
        ) : null}
      </div>
      {discard.node}
    </ModalShell>
  )
}
