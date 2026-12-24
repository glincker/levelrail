import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { SegmentedControl } from '@/components/ui/segmented-control'
import {
  WINDOWS,
  type RecoverySearch,
  type RecoveryWindow,
} from '../../lib/outageRecovery'
import { useAppListOptional } from '../../queries/apps'

function toLocalInput(iso: string | undefined): string {
  const at = iso ? new Date(iso) : null
  if (!at || Number.isNaN(at.getTime())) return ''
  const offset = at.getTimezoneOffset() * 60_000
  return new Date(at.getTime() - offset).toISOString().slice(0, 16)
}

function CustomRange({
  search,
  disabled,
  onApply,
}: {
  search: RecoverySearch
  disabled: boolean
  onApply: (since: string, until: string | undefined) => void
}) {
  const { t } = useTranslation('outageRecovery')
  const [from, setFrom] = useState(() => toLocalInput(search.since))
  const [to, setTo] = useState(() => toLocalInput(search.until))
  const invalid = Boolean(from && to && new Date(to) <= new Date(from))
  function apply(e: FormEvent) {
    e.preventDefault()
    if (!from || invalid) return
    onApply(
      new Date(from).toISOString(),
      to ? new Date(to).toISOString() : undefined,
    )
  }
  return (
    <form onSubmit={apply} className="flex flex-wrap items-end gap-2">
      <label className="grid gap-1 text-xs text-muted-foreground">
        {t('window.from')}
        <Input
          type="datetime-local"
          required
          value={from}
          disabled={disabled}
          onChange={(e) => {
            setFrom(e.target.value)
          }}
        />
      </label>
      <label className="grid gap-1 text-xs text-muted-foreground">
        {t('window.to')}
        <Input
          type="datetime-local"
          value={to}
          disabled={disabled}
          aria-invalid={invalid}
          onChange={(e) => {
            setTo(e.target.value)
          }}
        />
      </label>
      <Button type="submit" size="sm" disabled={disabled || !from || invalid}>
        {t('window.apply')}
      </Button>
      {invalid ? (
        <p role="alert" className="text-xs text-destructive">
          {t('window.order')}
        </p>
      ) : null}
    </form>
  )
}

export function WindowControls({
  search,
  disabled,
  onChange,
}: {
  search: RecoverySearch
  disabled: boolean
  onChange: (next: RecoverySearch) => void
}) {
  const { t } = useTranslation('outageRecovery')
  const apps = useAppListOptional().data ?? []
  const window: RecoveryWindow = search.window ?? '24h'
  const names = apps.map((a) => a.name)
  if (search.app && !names.includes(search.app)) names.push(search.app)
  return (
    <div className="flex flex-wrap items-end gap-3">
      <SegmentedControl
        aria-label={t('window.label')}
        value={window}
        disabled={disabled}
        options={WINDOWS.map((w) => ({ value: w, label: t(`window.${w}`) }))}
        onValueChange={(next) => {
          onChange({ window: next, app: search.app })
        }}
      />
      <NativeSelect
        aria-label={t('window.app')}
        value={search.app ?? ''}
        disabled={disabled}
        onChange={(e) => {
          onChange({ ...search, app: e.target.value || undefined })
        }}
      >
        <option value="">{t('window.allApps')}</option>
        {names.map((name) => (
          <option key={name} value={name}>
            {name}
          </option>
        ))}
      </NativeSelect>
      {window === 'custom' ? (
        <CustomRange
          search={search}
          disabled={disabled}
          onApply={(since, until) => {
            onChange({ window: 'custom', since, until, app: search.app })
          }}
        />
      ) : null}
    </div>
  )
}

// ref: 376299f8d58c
