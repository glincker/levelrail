import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { HUB_KINDS } from '../../lib/hubView'
import { EMPTY_HUB_FILTERS, type HubFilters } from '../../queries/hub'
import { HubSelect } from './HubSelect'

export function HubFilterBar({
  filters,
  apps,
  onChange,
}: Readonly<{
  filters: HubFilters
  apps: readonly string[]
  onChange: (next: HubFilters) => void
}>) {
  const { t } = useTranslation('hub')
  const active = filters.app !== '' || filters.kind !== ''
  return (
    <form
      role="search"
      aria-label={t('filters.label')}
      className="flex flex-wrap items-center gap-3"
      onSubmit={(e) => {
        e.preventDefault()
      }}
    >
      <HubSelect
        label={t('filters.app')}
        allLabel={t('filters.allApps')}
        value={filters.app}
        options={apps.map((a) => ({ value: a, label: a }))}
        onChange={(app) => {
          onChange({ ...filters, app })
        }}
      />
      <HubSelect
        label={t('filters.kind')}
        allLabel={t('filters.allKinds')}
        value={filters.kind}
        options={HUB_KINDS.map((k) => ({
          value: k,
          label: t(`kind.${k}`, { defaultValue: k }),
        }))}
        onChange={(kind) => {
          onChange({ ...filters, kind })
        }}
      />
      {active ? (
        <Button
          type="button"
          variant="ghost"
          size="sm"
          onClick={() => {
            onChange(EMPTY_HUB_FILTERS)
          }}
        >
          {t('filters.clear')}
        </Button>
      ) : null}
    </form>
  )
}
