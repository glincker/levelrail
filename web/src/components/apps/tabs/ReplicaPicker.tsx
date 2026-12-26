import { useTranslation } from 'react-i18next'
import { NativeSelect } from '@/components/ui/native-select'
import {
  replicaIndexOf,
  useAppContainers,
} from '../../../queries/appContainers'

// Shown only when the app runs more than one replica. A token that cannot
// list containers keeps the default, the first replica.
export function ReplicaPicker({
  name,
  value,
  onChange,
}: {
  name: string
  value: number
  onChange: (replica: number) => void
}) {
  const { t } = useTranslation('uiShared')
  const { data } = useAppContainers(name)
  const nodes = new Map<number, string>()
  for (const c of data ?? []) nodes.set(replicaIndexOf(c.name), c.node)
  if (nodes.size < 2 && value === 0) return null
  // A linked replica stays listed, so the select never shows a different one.
  if (!nodes.has(value)) nodes.set(value, '')
  const spread = new Set([...nodes.values()].filter(Boolean)).size > 1

  return (
    <label className="flex flex-wrap items-center gap-2 text-sm">
      <span className="font-medium">{t('replicaPicker.label')}</span>
      <NativeSelect
        value={value}
        onChange={(e) => onChange(Number(e.target.value))}
      >
        {[...nodes]
          .sort(([a], [b]) => a - b)
          .map(([index, node]) => (
            <option key={index} value={index}>
              {spread && node
                ? t('replicaPicker.optionOn', { n: index + 1, node })
                : t('replicaPicker.option', { n: index + 1 })}
            </option>
          ))}
      </NativeSelect>
      <span className="text-xs text-muted-foreground">
        {t('replicaPicker.hint')}
      </span>
    </label>
  )
}

// ref: 5689c7a6b3e6
