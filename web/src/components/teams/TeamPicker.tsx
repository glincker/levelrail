import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import type { TeamResource } from '../../queries/teams'
import { ListFilterInput } from '../ListFilterInput'
import { useListFilter } from '../useListFilter'
import { TeamRoleBadge } from './TeamRoleBadge'
import { TeamTabMeta } from './TeamTabMeta'

// A handful of tabs is quicker to scan than to search.
const SEARCH_ABOVE = 8

export function TeamPicker({
  teams,
  selectedId,
  onPick,
}: {
  teams: TeamResource[]
  selectedId: string
  onPick: (id: string) => void
}) {
  const { t } = useTranslation('teams')
  const label = (tm: TeamResource) =>
    tm.default ? t('page.defaultTeam') : tm.name
  const filter = useListFilter(teams, label)

  return (
    <div className="space-y-2">
      {teams.length > SEARCH_ABOVE ? (
        <ListFilterInput
          value={filter.query}
          onChange={filter.setQuery}
          matched={filter.shown.length}
        />
      ) : null}
      <div
        className="flex flex-wrap gap-2"
        role="tablist"
        aria-label={t('page.pick')}
      >
        {filter.shown.map((tm) => (
          <Button
            key={tm.id}
            type="button"
            role="tab"
            aria-selected={tm.id === selectedId}
            variant="outline"
            size="sm"
            className="aria-selected:border-state-accent aria-selected:bg-state-selected"
            onClick={() => {
              onPick(tm.id)
            }}
          >
            {label(tm)}
            {tm.role ? <TeamRoleBadge role={tm.role} /> : null}
            <TeamTabMeta team={tm} />
          </Button>
        ))}
      </div>
    </div>
  )
}

// ref: 64e493719b29
