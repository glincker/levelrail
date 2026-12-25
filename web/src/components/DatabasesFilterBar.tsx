import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { FunnelGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'
import { TONE } from '@/components/kit/tone'
import {
  DB_LOCATIONS,
  DB_STATUS_BUCKETS,
  EMPTY_DB_FILTERS,
  dbFiltersActive,
  type DbLocation,
  type DatabaseListFilters,
  type DbStatusBucket,
} from '../lib/databasesFilter'

const DOT: Record<DbStatusBucket, string> = {
  healthy: TONE.success.solid,
  attention: TONE.danger.solid,
  reconciling: TONE.warning.solid,
  asleep: TONE.info.solid,
  stopped: TONE.neutral.solid,
}

function toggle(list: string[], value: string): string[] {
  return list.includes(value)
    ? list.filter((v) => v !== value)
    : [...list, value]
}

/** DatabasesStatusStrip shows counts by status; each count is a quick filter. */
export function DatabasesStatusStrip({
  counts,
  active,
  onChange,
}: {
  counts: Record<DbStatusBucket, number>
  active: DbStatusBucket | null
  onChange: (next: DbStatusBucket | null) => void
}) {
  const { t } = useTranslation('databases')
  // Healthy and attention always show; an empty rare state would only be a chip that filters to nothing.
  const buckets = DB_STATUS_BUCKETS.filter(
    (b) =>
      b === 'healthy' || b === 'attention' || b === active || counts[b] > 0,
  )
  return (
    <div
      role="group"
      aria-label={t('filter.statusGroup')}
      className="flex flex-wrap items-center gap-2"
    >
      {buckets.map((bucket) => {
        const on = active === bucket
        return (
          <button
            key={bucket}
            type="button"
            aria-pressed={on}
            onClick={() => {
              onChange(on ? null : bucket)
            }}
            className={cn(
              'inline-flex shrink-0 items-center gap-1.5 rounded-full border px-3 py-1 text-sm transition-colors duration-150 max-sm:min-h-8 pointer-coarse:min-h-10 motion-reduce:transition-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring',
              on
                ? 'choice-active text-foreground'
                : 'border-border text-muted-foreground hover:bg-muted/60 hover:text-foreground',
            )}
          >
            <span
              aria-hidden="true"
              className={cn('size-2 rounded-full', DOT[bucket])}
            />
            <span className="font-medium tabular-nums text-foreground">
              {counts[bucket]}
            </span>
            {t(`filter.status.${bucket}`)}
          </button>
        )
      })}
    </div>
  )
}

export function DatabasesFilterBar({
  filters,
  engines,
  locations,
  tags = [],
  onChange,
}: {
  filters: DatabaseListFilters
  engines: string[]
  /** How many databases run in each place; one place needs no filter. */
  locations: Record<DbLocation, number>
  tags?: string[]
  onChange: (next: DatabaseListFilters) => void
}) {
  const { t } = useTranslation('databases')
  const [open, setOpen] = useState(false)
  const enginesId = useId()
  const places = DB_LOCATIONS.filter(
    (loc) => locations[loc] > 0 || filters.location === loc,
  )
  return (
    <div className="flex w-full flex-wrap items-center gap-2 sm:w-auto">
      <Input
        type="search"
        value={filters.q}
        placeholder={t('filter.search')}
        aria-label={t('filter.search')}
        className="h-8 w-full min-w-0 sm:w-48"
        onChange={(e) => {
          onChange({ ...filters, q: e.target.value })
        }}
      />
      {engines.length > 1 ? (
        <>
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="sm:hidden"
            aria-expanded={open}
            aria-controls={enginesId}
            onClick={() => {
              setOpen((v) => !v)
            }}
          >
            <FunnelGlassIcon size="1.4em" aria-hidden="true" />
            {filters.engines.length > 0
              ? t('filter.enginesCount', { count: filters.engines.length })
              : t('filter.engines')}
          </Button>
          <div
            id={enginesId}
            role="group"
            aria-label={t('filter.engines')}
            className={cn(
              'w-full flex-wrap items-center gap-2 sm:flex sm:w-auto',
              open ? 'flex' : 'hidden',
            )}
          >
            {engines.map((engine) => {
              const on = filters.engines.includes(engine)
              return (
                <Button
                  key={engine}
                  type="button"
                  size="sm"
                  variant={on ? 'default' : 'outline'}
                  aria-pressed={on}
                  className="capitalize"
                  onClick={() => {
                    onChange({
                      ...filters,
                      engines: toggle(filters.engines, engine),
                    })
                  }}
                >
                  {engine}
                </Button>
              )
            })}
          </div>
        </>
      ) : null}
      {places.length > 1 || filters.location ? (
        <div
          role="group"
          aria-label={t('location.filterGroup')}
          className="flex flex-wrap items-center gap-2"
        >
          {places.map((loc) => {
            const on = filters.location === loc
            return (
              <Button
                key={loc}
                type="button"
                size="sm"
                variant={on ? 'default' : 'outline'}
                aria-pressed={on}
                onClick={() => {
                  onChange({ ...filters, location: on ? null : loc })
                }}
              >
                {t(`location.short.${loc}`)}
              </Button>
            )
          })}
        </div>
      ) : null}
      {tags.length > 0 ? (
        <div
          role="group"
          aria-label={t('filter.tags')}
          className="flex flex-wrap items-center gap-2"
        >
          {tags.map((tag) => {
            const on = filters.tags.includes(tag)
            return (
              <Button
                key={tag}
                type="button"
                size="sm"
                variant={on ? 'default' : 'outline'}
                aria-pressed={on}
                onClick={() => {
                  onChange({ ...filters, tags: toggle(filters.tags, tag) })
                }}
              >
                {t('filter.tagOption', { tag })}
              </Button>
            )
          })}
        </div>
      ) : null}
      {dbFiltersActive(filters) ? (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          onClick={() => {
            onChange(EMPTY_DB_FILTERS)
          }}
        >
          {t('filter.clear')}
        </Button>
      ) : null}
    </div>
  )
}
