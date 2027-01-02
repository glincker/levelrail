import { useState, type KeyboardEvent } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  ChevronLeftGlassIcon,
  FunnelGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { Kbd } from '@/components/kit'
import { cn } from '@/lib/utils'
import type {
  DeploymentFilters,
  Facets,
  FilterKey,
} from '../../lib/deploymentFilters'
import {
  DEPLOYMENT_STATUSES,
  DEPLOYMENT_TRIGGERS,
} from '../../types/deployment'
import { FILTER_LABEL, optionLabel } from '../../lib/deploymentFilterLabels'
import { ClipReveal } from '@/components/ui/ClipReveal'

const FILTER_ORDER: FilterKey[] = [
  'author',
  'environment',
  'status',
  'app',
  'branch',
  'trigger',
]

const MULTI: FilterKey[] = ['status', 'trigger']

const HOUR_MS = 60 * 60 * 1000

const TIME_PRESETS = [
  { key: 'last24h', hours: 24 },
  { key: 'last7d', hours: 7 * 24 },
  { key: 'last30d', hours: 30 * 24 },
] as const

function optionsFor(key: FilterKey, facets: Facets): string[] {
  switch (key) {
    case 'status':
      return [...DEPLOYMENT_STATUSES]
    case 'trigger':
      return [...DEPLOYMENT_TRIGGERS]
    case 'environment': {
      const base = ['production', 'preview']
      return [
        ...base,
        ...facets.environment.filter((e) => !base.includes(e.toLowerCase())),
      ]
    }
    default:
      return facets[key]
  }
}

function isSelected(f: DeploymentFilters, key: FilterKey, v: string): boolean {
  if (key === 'status' || key === 'trigger') return f[key].includes(v)
  return f[key] === v
}

// role="menu" promises arrow key movement between its items.
function moveMenuFocus(e: KeyboardEvent<HTMLElement>) {
  const items = [
    ...e.currentTarget.querySelectorAll<HTMLElement>('[role^="menuitem"]'),
  ]
  const at = items.indexOf(document.activeElement as HTMLElement)
  const next: Record<string, number> = {
    ArrowDown: (at + 1) % items.length,
    ArrowUp: at <= 0 ? items.length - 1 : at - 1,
    Home: 0,
    End: items.length - 1,
  }
  const to = next[e.key]
  if (to === undefined) return
  e.preventDefault()
  items[to]?.focus()
}

function OptionButton({
  selected,
  label,
  onClick,
}: {
  selected: boolean
  label: string
  onClick: () => void
}) {
  return (
    <button
      type="button"
      role="menuitemcheckbox"
      aria-checked={selected}
      onClick={onClick}
      className={cn(
        'flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm outline-none hover:bg-muted focus-visible:bg-muted',
        selected && 'font-medium',
      )}
    >
      <CheckGlassIcon
        className={cn('size-5', !selected && 'invisible')}
        aria-hidden="true"
      />
      <span className="truncate">
        <ClipReveal text={label} />
        {label}
      </span>
    </button>
  )
}

export interface AddFilterMenuProps {
  filters: DeploymentFilters
  facets: Facets
  open: boolean
  onOpenChange: (open: boolean) => void
  onToggle: (key: FilterKey, value: string) => void
  /** RFC3339 start of the time window picked from a preset. */
  onSince: (since: string) => void
}

export function AddFilterMenu({
  filters,
  facets,
  open,
  onOpenChange,
  onToggle,
  onSince,
}: AddFilterMenuProps) {
  const { t } = useTranslation('deploys')
  const [key, setKey] = useState<FilterKey | null>(null)
  const [typed, setTyped] = useState('')
  // The group last drilled into, so going back returns focus to it.
  const [lastKey, setLastKey] = useState<FilterKey | null>(null)

  const changeOpen = (next: boolean) => {
    if (!next) {
      setKey(null)
      setTyped('')
      setLastKey(null)
    }
    onOpenChange(next)
  }

  const commit = (k: FilterKey, v: string) => {
    onToggle(k, v)
    if (!MULTI.includes(k)) changeOpen(false)
  }

  const options = key ? optionsFor(key, facets) : []
  const shown = options.filter((o) =>
    optionLabel(key ?? 'app', o)
      .toLowerCase()
      .includes(typed.toLowerCase()),
  )
  const canType = key !== null && !MULTI.includes(key)

  return (
    <Popover open={open} onOpenChange={changeOpen}>
      <PopoverTrigger
        render={
          <Button
            variant="outline"
            size="sm"
            aria-label={t('deployList.addFilter')}
          >
            <FunnelGlassIcon size="1.4em" aria-hidden="true" />
            {t('deployList.addFilter')}
            <span className="hidden sm:inline">
              <Kbd keys={['f']} />
            </span>
          </Button>
        }
      />
      <PopoverContent align="start" className="w-64 gap-1 p-1.5">
        {key === null ? (
          <div
            role="menu"
            aria-label={t('deployList.filterBy')}
            onKeyDown={moveMenuFocus}
            className="flex flex-col"
          >
            {FILTER_ORDER.map((k) => (
              <button
                key={k}
                type="button"
                role="menuitem"
                autoFocus={k === lastKey}
                onClick={() => {
                  setKey(k)
                  setLastKey(k)
                }}
                className="rounded-md px-2 py-1.5 text-left text-sm outline-none hover:bg-muted focus-visible:bg-muted"
              >
                {FILTER_LABEL[k]}
              </button>
            ))}
            <div
              role="group"
              aria-label={t('deployList.time.label')}
              className="mt-1 flex flex-col border-t border-border pt-1"
            >
              {TIME_PRESETS.map((p) => (
                <button
                  key={p.key}
                  type="button"
                  role="menuitem"
                  onClick={() => {
                    onSince(
                      new Date(Date.now() - p.hours * HOUR_MS).toISOString(),
                    )
                    changeOpen(false)
                  }}
                  className="rounded-md px-2 py-1.5 text-left text-sm outline-none hover:bg-muted focus-visible:bg-muted"
                >
                  {t(`deployList.time.${p.key}`)}
                </button>
              ))}
            </div>
          </div>
        ) : (
          <div className="flex flex-col gap-1">
            <button
              type="button"
              autoFocus={!canType}
              onClick={() => {
                setKey(null)
                setTyped('')
              }}
              className="flex items-center gap-1 rounded-md px-1.5 py-1 text-xs font-medium text-muted-foreground outline-none hover:bg-muted focus-visible:bg-muted"
            >
              <ChevronLeftGlassIcon className="size-4.5" aria-hidden="true" />
              {FILTER_LABEL[key]}
            </button>
            {canType && (
              <Input
                autoFocus
                value={typed}
                placeholder={t('deployList.findOrType', {
                  what: FILTER_LABEL[key].toLowerCase(),
                })}
                aria-label={t('deployList.valueLabel', {
                  what: FILTER_LABEL[key],
                })}
                onChange={(e) => {
                  setTyped(e.target.value)
                }}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && typed.trim()) {
                    e.preventDefault()
                    commit(key, typed.trim())
                  }
                }}
              />
            )}
            <div
              role="menu"
              aria-label={FILTER_LABEL[key]}
              onKeyDown={moveMenuFocus}
              className="flex max-h-64 flex-col overflow-y-auto"
            >
              {shown.length === 0 && (
                <p className="px-2 py-1.5 text-xs text-muted-foreground">
                  {canType && typed
                    ? t('deployList.enterToUse')
                    : t('deployList.nothingLoaded')}
                </p>
              )}
              {shown.map((o) => (
                <OptionButton
                  key={o}
                  selected={isSelected(filters, key, o)}
                  label={optionLabel(key, o)}
                  onClick={() => {
                    commit(key, o)
                  }}
                />
              ))}
            </div>
          </div>
        )}
      </PopoverContent>
    </Popover>
  )
}
