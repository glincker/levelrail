import { useTranslation } from 'react-i18next'
import { NativeSelect } from '@/components/ui/native-select'
import { SORT_OPTIONS, type SortBy } from '../../lib/appsListView'

export function AppsSortSelect({
  value,
  onChange,
}: Readonly<{ value: SortBy; onChange: (next: SortBy) => void }>) {
  const { t } = useTranslation('appRows')
  return (
    <NativeSelect
      className="rounded-full"
      aria-label={t('sort.label')}
      value={value}
      onChange={(e) => {
        onChange(e.target.value as SortBy)
      }}
    >
      {SORT_OPTIONS.map((o) => (
        <option key={o} value={o}>
          {`${t('sort.label')}: ${t(`sort.${o}`)}`}
        </option>
      ))}
    </NativeSelect>
  )
}

// ref: 1d69e4e603c5
