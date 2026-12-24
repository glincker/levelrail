import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import type { NodeResource } from '@/types/nodeDetail'
import { NODE_STATES, inNodeState, type NodeListFilter } from './nodeListFilter'

export function NodeListFilters({
  nodes,
  value,
  onChange,
}: {
  nodes: readonly NodeResource[]
  value: NodeListFilter
  onChange: (next: NodeListFilter) => void
}) {
  const { t } = useTranslation('nodes')
  return (
    <div className="flex flex-wrap items-center gap-2 pb-2">
      <Input
        type="search"
        value={value.query}
        placeholder={t('filter.search')}
        aria-label={t('filter.search')}
        className="h-8 w-full sm:w-56"
        onChange={(e) => {
          onChange({ ...value, query: e.target.value })
        }}
      />
      <div
        role="group"
        aria-label={t('filter.state')}
        className="flex flex-wrap gap-2"
      >
        {NODE_STATES.map((state) => {
          const count = nodes.filter((n) => inNodeState(n, state)).length
          const on = value.state === state
          if (count === 0 && !on) return null
          return (
            <Button
              key={state}
              type="button"
              size="sm"
              variant={on ? 'default' : 'outline'}
              aria-pressed={on}
              onClick={() => {
                onChange({ ...value, state: on ? null : state })
              }}
            >
              {t(`filter.states.${state}`)}
              <span className="text-xs tabular-nums">{count}</span>
            </Button>
          )
        })}
      </div>
    </div>
  )
}
