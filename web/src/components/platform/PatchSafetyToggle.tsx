import { useTranslation } from 'react-i18next'
import { Switch } from '@/components/ui/switch'
import { usePatchSafety, useSetPatchSafety } from '../../queries/patchSafety'

// Back up this server's databases before a patch run, and do not start without it.
export function PatchSafetyToggle({ nodeId }: Readonly<{ nodeId: string }>) {
  const { t } = useTranslation('patchSafety')
  const { data } = usePatchSafety(nodeId)
  const save = useSetPatchSafety(nodeId)
  if (!data) return null
  const missing = data.databases.filter((d) => d.missing_target)

  return (
    <div className="space-y-1 rounded-lg border border-border p-4">
      <label className="flex items-center justify-between gap-3 text-sm">
        <span>{t('label')}</span>
        <Switch
          checked={data.enabled}
          disabled={save.isPending}
          onCheckedChange={(on) => save.mutate(on)}
        />
      </label>
      <p className="text-xs text-muted-foreground">{t('hint')}</p>
      {data.enabled && missing.length > 0 ? (
        <p className="text-tone-danger text-xs">
          {t('missing', { names: missing.map((d) => d.name).join(', ') })}
        </p>
      ) : null}
      {save.isError ? (
        <p role="alert" className="text-tone-danger text-xs">
          {save.error.message}
        </p>
      ) : null}
    </div>
  )
}

// ref: 421356ee426d
