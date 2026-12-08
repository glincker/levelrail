import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { RemovableChip } from '@/components/ui/removable-chip'
import { toast } from '@/components/ui/toast'
import { useSetPreviewEnvExclude } from '../queries/appPreviewEnv'

// No endpoint lists the excluded keys, so only changes made here are shown as state.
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
  const [keptOut, setKeptOut] = useState<string[]>([])
  const sorted = [...keys].sort()
  const key = sorted.includes(selected) ? selected : (sorted[0] ?? '')

  if (key === '') return null

  const apply = (target: string, exclude: boolean) => {
    mutation.mutate(
      { key: target, exclude },
      {
        onSuccess: () => {
          setKeptOut((prev) => {
            const rest = prev.filter((k) => k !== target)
            return exclude ? [...rest, target] : rest
          })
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
          disabled={mutation.isPending}
          onClick={() => apply(key, true)}
        >
          {t('exclude')}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="outline"
          writeAction
          disabled={mutation.isPending}
          onClick={() => apply(key, false)}
        >
          {t('include')}
        </Button>
      </div>
      {keptOut.length > 0 ? (
        <div className="flex flex-wrap gap-2">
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
