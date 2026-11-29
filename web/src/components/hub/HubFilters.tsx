import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { NativeSelect } from '@/components/ui/native-select'
import { HUB_KINDS, HUB_STATUSES } from '../../lib/hubView'
import { EMPTY_HUB_FILTERS, type HubFilters } from '../../queries/hub'

function Field({
  label,
  value,
  allLabel,
  options,
  onChange,
}: Readonly<{
  label: string
  value: string
  allLabel: string
  options: readonly { value: string; label: string }[]
  onChange: (v: string) => void
}>) {
  return (
    <label className="flex items-center gap-1.5 text-xs text-muted-foreground">
      {label}
      <NativeSelect
        value={value}
        onChange={(e) => {
          onChange(e.target.value)
        }}
      >
        <option value="">{allLabel}</option>
        {options.map((o) => (
          <option key={o.value} value={o.value}>
            {o.label}
          </option>
        ))}
      </NativeSelect>
    </label>
  )
}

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
  const active =
    filters.app !== '' || filters.status !== '' || filters.kind !== ''
  return (
    <form
      role="search"
      aria-label={t('filters.label')}
      className="flex flex-wrap items-center gap-3"
      onSubmit={(e) => {
        e.preventDefault()
      }}
    >
      <Field
        label={t('filters.app')}
        allLabel={t('filters.allApps')}
        value={filters.app}
        options={apps.map((a) => ({ value: a, label: a }))}
        onChange={(app) => {
          onChange({ ...filters, app })
        }}
      />
      <Field
        label={t('filters.status')}
        allLabel={t('filters.allStatuses')}
        value={filters.status}
        options={HUB_STATUSES.map((s) => ({
          value: s,
          label: t(`status.${s}`, { defaultValue: s }),
        }))}
        onChange={(status) => {
          onChange({ ...filters, status })
        }}
      />
      <Field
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
