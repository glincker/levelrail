import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { AUDIT_RANGES, isAuditRange, type AuditRange } from '@/queries/auditLog'
import { CUSTOM_RANGE } from '@/lib/auditRange'

const ANY_VALUE = '__any__'
const METHODS = ['POST', 'PUT', 'PATCH', 'DELETE'] as const

export interface AuditFilterValue {
  range?: AuditRange
  actor: string
  method?: string
  // Calendar days (YYYY-MM-DD); set only for a custom range.
  from?: string
  to?: string
}

interface Props {
  value: AuditFilterValue
  onChange: (next: AuditFilterValue) => void
}

// Time range, method and actor; search, status and client stay on the page row.
export function AuditFilterBar({ value, onChange }: Props) {
  const { t } = useTranslation('auditLog')
  const [customOpen, setCustomOpen] = useState(false)
  const custom =
    customOpen || value.from !== undefined || value.to !== undefined
  return (
    <>
      <Select
        value={custom ? CUSTOM_RANGE : (value.range ?? ANY_VALUE)}
        onValueChange={(next) => {
          setCustomOpen(next === CUSTOM_RANGE)
          onChange({
            ...value,
            range: isAuditRange(next) ? next : undefined,
            from: next === CUSTOM_RANGE ? value.from : undefined,
            to: next === CUSTOM_RANGE ? value.to : undefined,
          })
        }}
      >
        <SelectTrigger aria-label={t('filters.rangeLabel')} className="w-36">
          <SelectValue placeholder={t('filters.anyTime')} />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={ANY_VALUE}>{t('filters.anyTime')}</SelectItem>
          {AUDIT_RANGES.map((r) => (
            <SelectItem key={r} value={r}>
              {t(`filters.range.${r}`)}
            </SelectItem>
          ))}
          <SelectItem value={CUSTOM_RANGE}>
            {t('filters.customRange')}
          </SelectItem>
        </SelectContent>
      </Select>
      {custom ? (
        <>
          <Input
            type="date"
            value={value.from ?? ''}
            max={value.to}
            onChange={(e) => {
              setCustomOpen(true)
              onChange({ ...value, from: e.target.value || undefined })
            }}
            aria-label={t('filters.fromDate')}
            className="w-40"
          />
          <Input
            type="date"
            value={value.to ?? ''}
            min={value.from}
            onChange={(e) => {
              setCustomOpen(true)
              onChange({ ...value, to: e.target.value || undefined })
            }}
            aria-label={t('filters.toDate')}
            className="w-40"
          />
        </>
      ) : null}
      <Select
        value={value.method ?? ANY_VALUE}
        onValueChange={(next) => {
          onChange({
            ...value,
            method: next && next !== ANY_VALUE ? next : undefined,
          })
        }}
      >
        <SelectTrigger aria-label={t('filters.methodLabel')} className="w-32">
          <SelectValue placeholder={t('filters.anyMethod')} />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={ANY_VALUE}>{t('filters.anyMethod')}</SelectItem>
          {METHODS.map((m) => (
            <SelectItem key={m} value={m}>
              {m}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <Input
        value={value.actor}
        onChange={(e) => {
          onChange({ ...value, actor: e.target.value })
        }}
        placeholder={t('filters.actorPlaceholder')}
        aria-label={t('filters.actorLabel')}
        className="w-40"
      />
    </>
  )
}
