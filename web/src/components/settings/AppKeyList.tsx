import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ChevronDownGlassIcon, RefreshCwGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'
import { groupKeys } from '../../lib/keyGroups'
import type { AppKeyStatus } from '../../queries/encryptionKeys'
import { TruncatedText } from '@/components/ui/TruncatedText'

const SEARCH_ABOVE = 8
const SEGMENTS = 10
function AgeBar({
  age,
  max,
  overdue,
}: Readonly<{ age: number; max: number; overdue: boolean }>) {
  const lit =
    max > 0
      ? Math.min(SEGMENTS, Math.max(1, Math.round((age / max) * SEGMENTS)))
      : 0
  return (
    <span aria-hidden="true" className="flex w-24 shrink-0 gap-px">
      {Array.from({ length: SEGMENTS }, (_, i) => (
        <span
          key={i}
          className={cn(
            'h-1.5 flex-1 rounded-xs',
            i < lit
              ? overdue
                ? 'bg-tone-warning-solid'
                : 'bg-tone-success-solid'
              : 'bg-muted',
          )}
        />
      ))}
    </span>
  )
}

function KeyRow({
  entry,
  max,
  onRotate,
}: Readonly<{
  entry: AppKeyStatus
  max: number
  onRotate: (app: string) => void
}>) {
  const { t } = useTranslation('encryptionKeys')
  return (
    <li className="flex min-h-10 items-center gap-3 border-b border-border px-3 py-1 last:border-b-0">
      <TruncatedText
        as="span"
        text={entry.app}
        className="min-w-0 flex-1 truncate text-sm font-medium"
      />
      <AgeBar age={entry.age_days} max={max} overdue={entry.overdue} />
      <span
        className={cn(
          'w-16 shrink-0 text-right text-xs tabular-nums',
          entry.overdue ? 'text-tone-warning' : 'text-muted-foreground',
        )}
      >
        {t('apps.age', { count: entry.age_days })}
      </span>
      <span className="hidden w-20 shrink-0 text-right text-xs text-muted-foreground tabular-nums sm:block">
        {t('apps.values', { count: entry.value_count })}
      </span>
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        onClick={() => onRotate(entry.app)}
        aria-label={`${t('apps.rotate')}: ${entry.app}`}
        title={t('apps.rotate')}
      >
        <RefreshCwGlassIcon size="1.4em" aria-hidden="true" />
      </Button>
    </li>
  )
}

function Group({
  title,
  keys,
  max,
  defaultOpen,
  forceOpen,
  onRotate,
}: Readonly<{
  title: string
  keys: AppKeyStatus[]
  max: number
  defaultOpen: boolean
  forceOpen: boolean
  onRotate: (app: string) => void
}>) {
  const id = useId()
  const [open, setOpen] = useState(defaultOpen)
  if (keys.length === 0) return null
  const shown = open || forceOpen
  return (
    <div className="rounded-lg border border-border bg-card">
      <button
        type="button"
        aria-expanded={shown}
        aria-controls={id}
        onClick={() => {
          setOpen(!open)
        }}
        className="flex min-h-10 w-full items-center gap-2 px-3 text-left text-sm font-medium focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
      >
        <ChevronDownGlassIcon
          size="1.4em"
          aria-hidden="true"
          className={cn(
            'transition-transform motion-reduce:transition-none',
            !shown && '-rotate-90',
          )}
        />
        {title}
        <span className="font-mono text-xs text-muted-foreground tabular-nums">
          {keys.length}
        </span>
      </button>
      {shown ? (
        <ul id={id} className="max-h-80 overflow-auto border-t border-border">
          {keys.map((entry) => (
            <KeyRow
              key={entry.app}
              entry={entry}
              max={max}
              onRotate={onRotate}
            />
          ))}
        </ul>
      ) : null}
    </div>
  )
}

export function AppKeyList({
  apps,
  maxAgeDays,
  onRotate,
}: Readonly<{
  apps: AppKeyStatus[]
  maxAgeDays: number
  onRotate: (app: string) => void
}>) {
  const { t } = useTranslation('encryptionKeys')
  const [query, setQuery] = useState('')
  const [overdueOnly, setOverdueOnly] = useState(false)
  const searchable = apps.length > SEARCH_ABOVE
  const needle = query.trim().toLowerCase()
  const filtered = apps.filter(
    (a) =>
      (!overdueOnly || a.overdue) &&
      (needle === '' || a.app.toLowerCase().includes(needle)),
  )
  const groups = groupKeys(filtered)
  const oldest = apps.reduce((m, a) => (a.age_days > m ? a.age_days : m), -1)
  const holdsAttention = (list: AppKeyStatus[]) =>
    list.some((a) => a.overdue || a.age_days === oldest)
  const all = groupKeys(apps)
  const filtering = needle !== '' || overdueOnly

  return (
    <div className="space-y-2">
      {searchable ? (
        <div className="flex flex-wrap items-center gap-2">
          <Input
            type="search"
            className="max-w-64"
            aria-label={t('search.label')}
            placeholder={t('search.placeholder')}
            value={query}
            onChange={(e) => {
              setQuery(e.target.value)
            }}
          />
          <Button
            type="button"
            size="sm"
            variant={overdueOnly ? 'default' : 'outline'}
            aria-pressed={overdueOnly}
            onClick={() => {
              setOverdueOnly(!overdueOnly)
            }}
          >
            {t('filter.overdue')}
          </Button>
        </div>
      ) : null}
      <Group
        title={t('groups.platform')}
        keys={groups.platform}
        max={maxAgeDays}
        defaultOpen={holdsAttention(all.platform)}
        forceOpen={filtering}
        onRotate={onRotate}
      />
      <Group
        title={t('groups.apps')}
        keys={groups.apps}
        max={maxAgeDays}
        defaultOpen={holdsAttention(all.apps) && !holdsAttention(all.platform)}
        forceOpen={filtering}
        onRotate={onRotate}
      />
      {filtered.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('noMatch')}</p>
      ) : null}
    </div>
  )
}
