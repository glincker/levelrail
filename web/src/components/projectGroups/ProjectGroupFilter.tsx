import { NativeSelect } from '../ui/native-select'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'

// Group picker for the project switcher and wall; empty value means every group.
export function ProjectGroupFilter({
  names,
  value,
  onChange,
}: {
  names: string[]
  value: string
  onChange: (name: string) => void
}) {
  const t = useUntypedNamespaceT('canvas')
  if (names.length === 0) return null
  return (
    <NativeSelect
      aria-label={t('wall.groups.filter')}
      value={value}
      onChange={(e) => onChange(e.target.value)}
      className="h-8"
    >
      <option value="">{t('wall.groups.all')}</option>
      {names.map((n) => (
        <option key={n} value={n}>
          {n}
        </option>
      ))}
    </NativeSelect>
  )
}

// ref: 4b89f917ab3f
