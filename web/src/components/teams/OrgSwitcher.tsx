import { useId, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import {
  CheckGlassIcon,
  PinGlassIcon,
  SearchGlassIcon,
  UsersGlassIcon,
} from '@thesvg/ui-react'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'
import {
  readOrgSwitcherPrefs,
  withPinToggled,
  withRecent,
  writeOrgSwitcherPrefs,
} from '../../lib/orgSwitcherStore'
import type { TeamResource } from '../../queries/teams'
import { OrgAvatar } from '../organizations/OrgAvatar'
import { TruncatedText } from '@/components/ui/TruncatedText'

export interface OrgListProps {
  teams: TeamResource[]
  /** Selected org id, empty for all organizations. */
  value: string
  onChange: (id: string) => void
  /** Called when the list is done, so the enclosing popover can close. */
  onClose: () => void
}

interface Row {
  id: string
  name: string
  section: 'all' | 'pinned' | 'recent' | 'rest'
  team?: TeamResource
}

const ROW_BASE =
  'flex min-w-0 flex-1 items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm outline-none'

// Searchable organization list inside the header scope picker. Hidden when there
// is only one org, since there is nothing to switch to.
export function OrgList({ teams, value, onChange, onClose }: OrgListProps) {
  const { t } = useTranslation('teams')
  const [search, setSearch] = useState('')
  const [highlighted, setHighlighted] = useState(0)
  const [prefs, setPrefs] = useState(readOrgSwitcherPrefs)
  const listId = useId()
  const optionId = (i: number) => `${listId}-opt-${i}`

  const rows = useMemo<Row[]>(() => {
    const q = search.trim().toLowerCase()
    const byId = new Map(teams.map((tm) => [tm.id, tm]))
    const mk = (tm: TeamResource, section: Row['section']): Row => ({
      id: tm.id,
      name: tm.default ? t('page.defaultTeam') : tm.name,
      section,
      team: tm,
    })
    const matches = (r: Row) =>
      q === '' || `${r.name} ${r.team?.slug ?? ''}`.toLowerCase().includes(q)
    const out: Row[] = []
    const all: Row = { id: '', name: t('switcher.allTeams'), section: 'all' }
    if (matches(all)) out.push(all)
    const used = new Set<string>()
    const take = (list: string[], section: Row['section']) => {
      for (const id of list) {
        const tm = byId.get(id)
        if (!tm || used.has(id)) continue
        const r = mk(tm, section)
        if (!matches(r)) continue
        used.add(id)
        out.push(r)
      }
    }
    take(prefs.pinned, 'pinned')
    take(
      prefs.recent.filter((r) => r !== value || q === ''),
      'recent',
    )
    take(
      teams.map((tm) => tm.id),
      'rest',
    )
    return out
  }, [teams, search, prefs, value, t])

  if (teams.length < 2) return null

  const sectionLabel: Record<Row['section'], string> = {
    all: '',
    pinned: t('switcher.pinned'),
    recent: t('switcher.recent'),
    rest: t('switcher.allOrgs'),
  }

  const commit = (row: Row | undefined) => {
    if (!row) return
    const next = withRecent(readOrgSwitcherPrefs(), row.id)
    writeOrgSwitcherPrefs(next)
    setPrefs(next)
    onChange(row.id)
  }

  const togglePin = (id: string) => {
    const next = withPinToggled(readOrgSwitcherPrefs(), id)
    writeOrgSwitcherPrefs(next)
    setPrefs(next)
  }

  const move = (index: number) => {
    const next = Math.min(Math.max(index, 0), rows.length - 1)
    setHighlighted(next)
    document.getElementById(optionId(next))?.scrollIntoView?.({
      block: 'nearest',
    })
  }

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      move(highlighted + 1)
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      move(highlighted - 1)
    } else if (e.key === 'Enter' && e.target instanceof HTMLInputElement) {
      e.preventDefault()
      commit(rows[highlighted])
    }
  }

  return (
    <div onKeyDown={onKeyDown}>
      <div className="relative mb-1.5">
        <SearchGlassIcon
          className="pointer-events-none absolute top-1/2 left-2 size-5 -translate-y-1/2 text-muted-foreground"
          aria-hidden="true"
        />
        <Input
          autoFocus
          value={search}
          role="searchbox"
          aria-label={t('switcher.search')}
          aria-controls={listId}
          aria-activedescendant={
            rows.length > 0 ? optionId(highlighted) : undefined
          }
          placeholder={t('switcher.search')}
          className="h-8 pl-9 text-sm"
          onChange={(e) => {
            setSearch(e.target.value)
            setHighlighted(0)
          }}
        />
      </div>
      <div
        id={listId}
        role="listbox"
        aria-label={t('switcher.team')}
        className="max-h-64 overflow-y-auto"
      >
        {rows.length === 0 ? (
          <p className="px-2 py-3 text-sm text-muted-foreground">
            {t('switcher.noMatch')}
          </p>
        ) : (
          rows.map((row, i) => {
            const heading =
              row.section !== 'all' && rows[i - 1]?.section !== row.section
            return (
              <div key={`${row.section}-${row.id}`}>
                {heading && (
                  <p className="px-2 pt-1.5 pb-0.5 text-xs text-muted-foreground">
                    {sectionLabel[row.section]}
                  </p>
                )}
                <div className="flex items-center gap-1">
                  <div
                    id={optionId(i)}
                    role="option"
                    tabIndex={-1}
                    aria-selected={row.id === value}
                    className={cn(
                      ROW_BASE,
                      'cursor-pointer',
                      i === highlighted && 'bg-muted',
                    )}
                    onMouseEnter={() => setHighlighted(i)}
                    onClick={() => commit(row)}
                  >
                    {row.team ? (
                      <OrgAvatar
                        id={row.team.id}
                        name={row.team.name}
                        avatarUrl={row.team.avatar_url}
                        size="xs"
                      />
                    ) : (
                      <UsersGlassIcon size="1.4em" aria-hidden="true" />
                    )}
                    <TruncatedText
                      as="span"
                      text={row.name}
                      className="min-w-0 flex-1 truncate"
                    />
                    {row.id === value && (
                      <CheckGlassIcon
                        className="size-5 shrink-0"
                        aria-hidden="true"
                      />
                    )}
                  </div>
                  {row.team && (
                    <button
                      type="button"
                      aria-pressed={prefs.pinned.includes(row.id)}
                      aria-label={t('switcher.pin', { name: row.name })}
                      className={cn(
                        'shrink-0 rounded-md p-1 outline-none hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring',
                        prefs.pinned.includes(row.id)
                          ? 'text-foreground'
                          : 'text-muted-foreground',
                      )}
                      onClick={() => togglePin(row.id)}
                    >
                      <PinGlassIcon className="size-5" aria-hidden="true" />
                    </button>
                  )}
                </div>
              </div>
            )
          })
        )}
      </div>
      <Link
        to="/settings/organizations"
        className="mt-1.5 flex items-center rounded-md border-t px-2 pt-2 pb-1 text-sm text-muted-foreground outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
        onClick={onClose}
      >
        {t('switcher.manage')}
      </Link>
    </div>
  )
}
