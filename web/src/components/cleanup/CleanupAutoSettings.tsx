import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { useSetRuntimeSetting } from '../../queries/runtimeSettings'
import {
  CLEANUP_AUTO_KEY,
  CLEANUP_LOW_DISK_KEY,
  CLEANUP_TARGET_FREE_KEY,
  validPercents,
} from '../../lib/cleanupDisk'

/** Auto cleanup toggle and the two free-space thresholds, saved through runtime settings. */
export function CleanupAutoSettings({
  auto,
  low,
  target,
  canEdit,
}: {
  auto: boolean
  low: number
  target: number
  canEdit: boolean
}) {
  const { t } = useTranslation('cleanup')
  const save = useSetRuntimeSetting()
  const [lowText, setLowText] = useState(String(low))
  const [targetText, setTargetText] = useState(String(target))
  const valid = validPercents(Number(lowText), Number(targetText))
  const dirty = Number(lowText) !== low || Number(targetText) !== target

  function put(key: string, value: string) {
    return save.mutateAsync({ key, value })
  }

  function fail(err: unknown) {
    toast.add({
      type: 'error',
      title: t('disk.auto.saveError', {
        message: err instanceof Error ? err.message : String(err),
      }),
    })
  }

  function saveThresholds() {
    void (async () => {
      try {
        await put(CLEANUP_LOW_DISK_KEY, lowText)
        await put(CLEANUP_TARGET_FREE_KEY, targetText)
        toast.add({ type: 'success', title: t('disk.auto.saved') })
      } catch (err) {
        fail(err)
      }
    })()
  }

  return (
    <section
      aria-label={t('disk.auto.title')}
      className="space-y-3 rounded-lg border border-border bg-card p-4"
    >
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <h2 id="cleanup-auto-title" className="text-sm font-medium">
            {t('disk.auto.title')}
          </h2>
          <p className="text-sm text-muted-foreground">{t('disk.auto.hint')}</p>
        </div>
        <Switch
          aria-labelledby="cleanup-auto-title"
          checked={auto}
          disabled={!canEdit || save.isPending}
          onCheckedChange={(next) => {
            put(CLEANUP_AUTO_KEY, String(next)).catch(fail)
          }}
        />
      </div>
      <div className="flex flex-wrap items-end gap-3">
        <label className="space-y-1 text-xs text-muted-foreground">
          {t('disk.auto.low')}
          <Input
            type="number"
            inputMode="numeric"
            min={1}
            max={90}
            value={lowText}
            disabled={!canEdit}
            aria-invalid={!valid}
            className="w-28"
            onChange={(e) => {
              setLowText(e.target.value)
            }}
          />
        </label>
        <label className="space-y-1 text-xs text-muted-foreground">
          {t('disk.auto.target')}
          <Input
            type="number"
            inputMode="numeric"
            min={2}
            max={95}
            value={targetText}
            disabled={!canEdit}
            aria-invalid={!valid}
            className="w-28"
            onChange={(e) => {
              setTargetText(e.target.value)
            }}
          />
        </label>
        <Button
          size="sm"
          disabled={!canEdit || !dirty || !valid || save.isPending}
          onClick={saveThresholds}
        >
          {t('disk.auto.save')}
        </Button>
      </div>
      {!valid ? (
        <p role="alert" className="text-xs text-destructive">
          {t('disk.auto.invalid')}
        </p>
      ) : null}
    </section>
  )
}

// ref: 11a50e5093c4
