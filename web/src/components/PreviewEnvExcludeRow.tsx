import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { RemovableChip } from '@/components/ui/removable-chip'
import { toast } from '@/components/ui/toast'
import {
  usePreviewEnvExcludes,
  useSetPreviewEnvExclude,
} from '../queries/appPreviewEnv'

export function PreviewEnvExcludeRow({
  appName,
  keys,
}: {
  appName: string
  keys: string[]
}) {
  const { t } = useTranslation('envEditor', { keyPrefix: 'previewExclude' })
  const mutation = useSetPreviewEnvExclude(appName)
  const [selected, setSelected] = useState('')
  const excludes = usePreviewEnvExcludes(appName)
  const keptOut = excludes.data ?? []
  const sorted = [...keys].sort()
  const key = sorted.includes(selected) ? selected : (sorted[0] ?? '')

  if (key === '' && keptOut.length === 0) return null

  const apply = (target: string, exclude: boolean) => {
    mutation.mutate(
      { key: target, exclude },
      {
        onSuccess: () => {
          toast.add({
            title: t(exclude ? 'excluded' : 'included', { key: target }),
            type: 'success',
          })
        },
      },
    )
  }

  return (
    <div className="mt-4 space-y-2 border-t pt-4">
      <div className="flex flex-wrap items-center gap-2">
        <Label htmlFor="preview-exclude-key">{t('label')}</Label>
        <NativeSelect
          id="preview-exclude-key"
          className="font-mono"
          value={key}
          onChange={(e) => setSelected(e.target.value)}
        >
          {sorted.map((k) => (
            <option key={k} value={k}>
              {k}
            </option>
          ))}
        </NativeSelect>
        <Button
          type="button"
          size="sm"
          writeAction
          disabled={mutation.isPending || key === '' || keptOut.includes(key)}
          onClick={() => apply(key, true)}
        >
          {t('exclude')}
        </Button>
      </div>
      {excludes.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {excludes.error.message}
        </p>
      ) : null}
      {excludes.isSuccess && keptOut.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('none')}</p>
      ) : null}
      {keptOut.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-sm font-medium">{t('current')}</span>
          {keptOut.map((k) => (
            <RemovableChip key={k} label={k} onRemove={() => apply(k, false)} />
          ))}
        </div>
      ) : null}
      <p className="text-xs text-muted-foreground">{t('hint')}</p>
    </div>
  )
}

// ref: a32f5a4193bb
