import { useTranslation } from 'react-i18next'
import { Input } from '@/components/ui/input'

export function ListFilterInput({
  value,
  onChange,
  matched,
}: {
  value: string
  onChange: (next: string) => void
  matched: number
}) {
  const { t } = useTranslation('listFilter')
  return (
    <div className="space-y-2">
      <Input
        type="search"
        className="w-full sm:w-64"
        aria-label={t('search')}
        placeholder={t('search')}
        value={value}
        onChange={(e) => {
          onChange(e.target.value)
        }}
      />
      {matched === 0 ? (
        <p role="status" className="text-sm text-muted-foreground">
          {t('noMatch')}
        </p>
      ) : null}
    </div>
  )
}

// ref: 6c69cdb1afda
