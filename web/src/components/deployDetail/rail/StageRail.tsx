import { TerminalGlassIcon } from '@thesvg/ui-react'
import { useEffect, useRef, type KeyboardEvent } from 'react'
import { cn } from '@/lib/utils'
import { formatStepDuration, type RailStage } from '../../../lib/deployRail'
import { useDeployDetailT } from '../useDeployDetailT'
import { RAIL_PANEL_ID, railTabId, type RailSelection } from './railIds'
import { RailStatusIcon } from './RailStatusIcon'

const STEP_BY_KEY: Record<string, number> = {
  ArrowDown: 1,
  ArrowRight: 1,
  ArrowUp: -1,
  ArrowLeft: -1,
}

/** Stage tabs: a column when there is room, a sideways scroller when not. */
export function StageRail({
  stages,
  selected,
  onSelect,
}: {
  stages: RailStage[]
  selected: RailSelection
  onSelect: (id: RailSelection) => void
}) {
  const { t } = useDeployDetailT()
  const ids: RailSelection[] = [...stages.map((s) => s.id), 'raw']
  const list = useRef<HTMLDivElement>(null)
  // Keeps the selected stage visible in the narrow scroller without moving the page.
  useEffect(() => {
    const box = list.current
    const tab = document.getElementById(railTabId(selected))
    if (!box || !tab) return
    const over =
      tab.getBoundingClientRect().right - box.getBoundingClientRect().right
    const under =
      tab.getBoundingClientRect().left - box.getBoundingClientRect().left
    if (over > 0) box.scrollLeft += over
    else if (under < 0) box.scrollLeft += under
  }, [selected])

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const at = ids.indexOf(selected)
    let next: number
    if (e.key in STEP_BY_KEY) {
      next = (at + (STEP_BY_KEY[e.key] ?? 0) + ids.length) % ids.length
    } else if (e.key === 'Home') next = 0
    else if (e.key === 'End') next = ids.length - 1
    else return
    e.preventDefault()
    const id = ids[next] ?? 'raw'
    onSelect(id)
    document.getElementById(railTabId(id))?.focus()
  }

  const tab = (id: RailSelection) => ({
    id: railTabId(id),
    type: 'button' as const,
    role: 'tab',
    'aria-selected': selected === id,
    'aria-controls': RAIL_PANEL_ID,
    tabIndex: selected === id ? 0 : -1,
    onClick: () => {
      onSelect(id)
    },
    className: cn(
      'flex shrink-0 items-center gap-2 rounded-md px-3 py-2 text-left text-sm focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none @2xl:w-full',
      selected === id
        ? 'bg-muted font-medium text-foreground'
        : 'text-muted-foreground hover:bg-muted/60 hover:text-foreground',
    ),
  })

  return (
    <div
      ref={list}
      role="tablist"
      aria-label={t('deployRail.stages')}
      onKeyDown={onKeyDown}
      className="flex gap-1 overflow-x-auto border-b border-border p-2 @2xl:w-52 @2xl:shrink-0 @2xl:flex-col @2xl:overflow-visible @2xl:border-r @2xl:border-b-0"
    >
      {stages.map((s) => (
        <button key={s.id} {...tab(s.id)}>
          <RailStatusIcon status={s.status} />
          <span
            className={cn(
              'whitespace-nowrap',
              s.status === 'failed' && 'text-tone-danger',
            )}
          >
            {t(`trace.group.${s.id}`)}
          </span>
          <span className="sr-only">{t(`deployRail.status.${s.status}`)}</span>
          {s.durationMs ? (
            <span className="text-xs font-normal whitespace-nowrap text-muted-foreground tabular-nums @2xl:ml-auto">
              {formatStepDuration(s.durationMs)}
            </span>
          ) : null}
        </button>
      ))}
      <button {...tab('raw')}>
        <TerminalGlassIcon className="size-4 shrink-0" aria-hidden="true" />
        <span className="whitespace-nowrap">{t('deployRail.raw')}</span>
      </button>
    </div>
  )
}

// ref: ebf5b5a2ba54
