import { useId, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'
import { ZoneRow, type ZoneRowZone } from './ZoneRow'

export const ALL_ZONES = ''

// Rail on wide screens, a wrapping chip row below 900px. Never a dropdown.
export function ZonePicker({
  zones,
  value,
  onChange,
  allowAll = false,
  badges,
  className,
}: Readonly<{
  zones: ZoneRowZone[]
  value: string
  onChange: (id: string) => void
  allowAll?: boolean
  badges?: Readonly<Record<string, string>>
  className?: string
}>) {
  const { t } = useTranslation('cloudflareHub')
  const uid = useId()
  const [query, setQuery] = useState('')
  const [cursor, setCursor] = useState(-1)

  const shown = useMemo(() => {
    const q = query.trim().toLowerCase()
    return q ? zones.filter((z) => z.name.toLowerCase().includes(q)) : zones
  }, [zones, query])

  const ids = useMemo(
    () =>
      allowAll
        ? [ALL_ZONES, ...shown.map((z) => z.id)]
        : shown.map((z) => z.id),
    [allowAll, shown],
  )
  const optId = (id: string) => `${uid}-${id || 'all'}`
  const activeId = cursor >= 0 && cursor < ids.length ? ids[cursor] : undefined

  const move = (to: number) =>
    setCursor(Math.max(0, Math.min(ids.length - 1, to)))
  const onKeyDown = (e: React.KeyboardEvent) => {
    const cur = cursor < 0 ? Math.max(0, ids.indexOf(value)) : cursor
    if (e.key === 'ArrowDown' || e.key === 'ArrowRight') {
      e.preventDefault()
      move(cursor < 0 ? cur : cur + 1)
    } else if (e.key === 'ArrowUp' || e.key === 'ArrowLeft') {
      e.preventDefault()
      move(cur - 1)
    } else if (e.key === 'Home') {
      e.preventDefault()
      move(0)
    } else if (e.key === 'End') {
      e.preventDefault()
      move(ids.length - 1)
    } else if ((e.key === 'Enter' || e.key === ' ') && activeId !== undefined) {
      e.preventDefault()
      onChange(activeId)
    }
  }

  return (
    <div className={cn('grid content-start gap-2', className)}>
      <div className="flex items-center gap-2">
        <Input
          type="search"
          aria-label={t('zonePicker.search')}
          placeholder={t('zonePicker.search')}
          value={query}
          onChange={(e) => {
            setQuery(e.target.value)
            setCursor(-1)
          }}
          onKeyDown={(e) => {
            if (e.key === 'ArrowDown') {
              e.preventDefault()
              document.getElementById(`${uid}-list`)?.focus()
            }
          }}
          className="min-w-0 flex-1"
        />
        <span
          aria-live="polite"
          className="shrink-0 text-xs text-muted-foreground"
        >
          {t('zonePicker.count', { count: shown.length })}
        </span>
      </div>
      <div
        id={`${uid}-list`}
        role="listbox"
        tabIndex={0}
        aria-label={t('zonePicker.label')}
        aria-activedescendant={
          activeId === undefined ? undefined : optId(activeId)
        }
        onKeyDown={onKeyDown}
        onBlur={() => setCursor(-1)}
        className="flex flex-wrap gap-1.5 rounded-lg focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none min-[900px]:max-h-[60vh] min-[900px]:flex-col min-[900px]:flex-nowrap min-[900px]:gap-0.5 min-[900px]:overflow-y-auto"
      >
        {allowAll ? (
          <div
            id={optId(ALL_ZONES)}
            role="option"
            aria-selected={value === ALL_ZONES}
            tabIndex={-1}
            onClick={() => onChange(ALL_ZONES)}
            className={cn(
              'flex min-h-8 cursor-pointer items-center rounded-glinr-pill border px-2.5 py-1 text-sm transition-colors hover:bg-accent min-[900px]:rounded-lg min-[900px]:border-transparent',
              value === ALL_ZONES
                ? 'border-ring bg-accent font-medium'
                : 'border-input',
              activeId === ALL_ZONES ? 'ring-2 ring-ring' : '',
            )}
          >
            {t('zonePicker.all')}
          </div>
        ) : null}
        {shown.map((z) => (
          <ZoneRow
            key={z.id}
            zone={z}
            optionId={optId(z.id)}
            selected={z.id === value}
            active={activeId === z.id}
            badge={badges?.[z.id]}
            onSelect={onChange}
          />
        ))}
        {shown.length === 0 ? (
          <p className="px-2 py-1 text-xs text-muted-foreground">
            {t('zonePicker.noMatch')}
          </p>
        ) : null}
      </div>
    </div>
  )
}

export function ZonePickerLayout({
  picker,
  children,
}: Readonly<{ picker: React.ReactNode; children: React.ReactNode }>) {
  return (
    <div className="grid gap-4 min-[900px]:grid-cols-[15rem_minmax(0,1fr)]">
      {picker}
      <div className="grid min-w-0 content-start gap-4">{children}</div>
    </div>
  )
}

// ref: e47a12c9d6b0

// ref: ded388054961
