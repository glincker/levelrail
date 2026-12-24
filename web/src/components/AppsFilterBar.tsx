import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TagFilter } from './TagFilter'
import { CopyListView } from './CopyListView'
import { useDebouncedValue } from '../hooks/useDebouncedValue'
import { SEARCH_DEBOUNCE_MS } from '../lib/searchDebounce'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  EMPTY_FILTERS,
  filtersActive,
  type AppListFilters,
} from '../lib/appViews'

function toggle(list: string[], value: string): string[] {
  return list.includes(value)
    ? list.filter((v) => v !== value)
    : [...list, value]
}

export function AppsFilterBar({
  filters,
  environments,
  onChange,
}: {
  filters: AppListFilters
  environments: string[]
  onChange: (next: AppListFilters) => void
}) {
  const { t } = useTranslation('appRows')
  const [text, setText] = useState(filters.query)
  const debounced = useDebouncedValue(text, SEARCH_DEBOUNCE_MS)
  const [urlQuery, setUrlQuery] = useState(filters.query)
  if (filters.query !== urlQuery) {
    setUrlQuery(filters.query)
    setText(filters.query)
  }
  useEffect(() => {
    if (debounced !== filters.query) onChange({ ...filters, query: debounced })
    // Only a settled edit should push to the URL; a URL-driven change is handled above.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [debounced])

  return (
    <div className="flex flex-wrap items-center gap-2">
      <Input
        value={text}
        type="search"
        placeholder={t('listFilter.search')}
        aria-label={t('listFilter.search')}
        className="h-8 min-w-0 flex-1 sm:w-56 sm:flex-none"
        onChange={(e) => {
          setText(e.target.value)
        }}
      />
      {environments.map((env) => {
        const on = filters.environments.includes(env)
        return (
          <Button
            key={env}
            type="button"
            size="sm"
            variant="outline"
            className={
              on
                ? 'border-state-accent bg-state-selected text-foreground dark:border-state-accent dark:bg-state-selected'
                : undefined
            }
            aria-pressed={on}
            onClick={() => {
              onChange({
                ...filters,
                environments: toggle(filters.environments, env),
              })
            }}
          >
            {env}
          </Button>
        )
      })}
      <TagFilter
        selected={filters.tags}
        onChange={(tags) => {
          onChange({ ...filters, tags })
        }}
      />
      <CopyListView
        resource="apps"
        environment={
          filters.environments.length === 1
            ? filters.environments[0]
            : undefined
        }
        partial={
          filters.query !== '' ||
          filters.tags.length > 0 ||
          filters.environments.length > 1
        }
      />
      {filtersActive(filters) ? (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          onClick={() => {
            onChange(EMPTY_FILTERS)
          }}
        >
          {t('listFilter.clear')}
        </Button>
      ) : null}
    </div>
  )
}
