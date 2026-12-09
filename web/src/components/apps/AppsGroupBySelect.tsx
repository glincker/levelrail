import { NativeSelect } from '@/components/ui/native-select'
import { useTranslation } from 'react-i18next'
import { GROUP_BY_OPTIONS, type GroupBy } from '../../lib/appsGroup'

export function AppsGroupBySelect({
  value,
  onChange,
}: {
  value: GroupBy
  onChange: (next: GroupBy) => void
}) {
  const { t } = useTranslation('appRows')
  return (
    <NativeSelect
      className="rounded-full"
      aria-label={t('group.label')}
      value={value}
      onChange={(e) => {
        onChange(e.target.value as GroupBy)
      }}
    >
      {GROUP_BY_OPTIONS.map((o) => (
        <option key={o} value={o}>
          {o === 'none'
            ? t('group.none')
            : `${t('group.label')}: ${t(`group.${o}`)}`}
        </option>
      ))}
    </NativeSelect>
  )
}
