import { useRef, type KeyboardEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { EllipsisGlassIcon, PlusGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { cn } from '@/lib/utils'
import { MAX_VISIBLE_TABS, splitTabs, START_TAB } from '@/lib/dashboardTabs'
import { BoardTabMenu, type BoardActions } from './BoardTabMenu'

// Tabs take the even slots so the caret can sit right after the active one.
const ORDER = [
  'order-1',
  'order-2',
  'order-3',
  'order-4',
  'order-5',
  'order-6',
  'order-7',
  'order-8',
]

export interface TabBarProps {
  shown: string[]
  hidden: string[]
  selected: string
  labelOf: (id: string) => string
  onSelect: (id: string) => void
  /** Actions of the selected saved board, listed under the caret. */
  boardActions?: BoardActions | null
  /** Opens the new board picker from the "+" tile. */
  onAdd: () => void
  onHide: (id: string) => void
  onShow: (id: string) => void
  /** Moves a tab to where another one sits. */
  onMove: (id: string, overId: string) => void
}

/** The view tabs above the dashboard: arrow keys move focus, Shift+arrows reorder, Delete hides. */
export function DashboardTabBar({
  shown,
  hidden,
  selected,
  labelOf,
  onSelect,
  boardActions = null,
  onAdd,
  onHide,
  onShow,
  onMove,
}: TabBarProps) {
  const { t } = useTranslation('dashboard')
  const refs = useRef(new Map<string, HTMLButtonElement>())
  const { visible, overflow } = splitTabs(shown, selected, MAX_VISIBLE_TABS)
  const at = shown.indexOf(selected)
  const left = shown[at - 1]
  const right = shown[at + 1]

  const canHide = selected !== START_TAB
  const menuShown =
    visible.includes(selected) &&
    Boolean(boardActions || left || right || canHide)

  function focusTab(id: string | undefined) {
    if (!id) return
    onSelect(id)
    refs.current.get(id)?.focus()
  }

  function onKeyDown(e: KeyboardEvent<HTMLButtonElement>, id: string) {
    const i = visible.indexOf(id)
    if (e.shiftKey && (e.key === 'ArrowLeft' || e.key === 'ArrowRight')) {
      e.preventDefault()
      const over = shown[shown.indexOf(id) + (e.key === 'ArrowLeft' ? -1 : 1)]
      if (over) onMove(id, over)
      return
    }
    if (e.key === 'ArrowRight') {
      e.preventDefault()
      focusTab(visible[(i + 1) % visible.length])
    } else if (e.key === 'ArrowLeft') {
      e.preventDefault()
      focusTab(visible[(i - 1 + visible.length) % visible.length])
    } else if (e.key === 'Home') {
      e.preventDefault()
      focusTab(visible[0])
    } else if (e.key === 'End') {
      e.preventDefault()
      focusTab(visible[visible.length - 1])
    } else if (e.key === 'Delete' && id !== START_TAB) {
      e.preventDefault()
      onHide(id)
    }
  }

  return (
    <div className="flex max-w-full min-w-0 items-center gap-2">
      <div className="flex min-w-0 items-stretch overflow-x-auto overflow-y-hidden overscroll-x-contain rounded-full bg-(--glinr-surface-sunken) p-0.5 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
        <div role="tablist" aria-label={t('tabs.label')} className="contents">
          {visible.map((id, i) => {
            const active = id === selected
            return (
              <button
                key={id}
                ref={(el) => {
                  if (el) refs.current.set(id, el)
                  else refs.current.delete(id)
                }}
                type="button"
                role="tab"
                id={`dashboard-tab-${id}`}
                aria-selected={active}
                aria-controls="dashboard-tabpanel"
                tabIndex={active ? 0 : -1}
                onClick={() => {
                  onSelect(id)
                }}
                onKeyDown={(e) => {
                  onKeyDown(e, id)
                }}
                className={cn(
                  'h-8 max-w-48 shrink-0 cursor-pointer truncate border px-4 text-sm font-medium transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset motion-reduce:transition-none',
                  ORDER[i * 2],
                  active
                    ? 'border-state-accent bg-state-selected font-semibold text-foreground'
                    : 'rounded-full border-transparent text-muted-foreground hover:text-foreground',
                  active &&
                    (menuShown
                      ? 'rounded-l-full border-r-0 pr-2'
                      : 'rounded-full'),
                )}
              >
                {labelOf(id)}
              </button>
            )
          })}
        </div>
        {menuShown ? (
          <BoardTabMenu
            name={labelOf(selected)}
            board={boardActions}
            onMoveLeft={left ? () => onMove(selected, left) : undefined}
            onMoveRight={right ? () => onMove(selected, right) : undefined}
            onHide={canHide ? () => onHide(selected) : undefined}
            className={cn(
              'rounded-r-full border border-l-0 border-state-accent bg-state-selected text-foreground',
              ORDER[visible.indexOf(selected) * 2 + 1],
            )}
          />
        ) : null}
        <button
          type="button"
          aria-label={t('tabs.add')}
          title={t('tabs.add')}
          aria-haspopup="dialog"
          onClick={onAdd}
          className="group order-last flex h-8 shrink-0 cursor-pointer items-center rounded-full px-2 text-muted-foreground outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset"
        >
          <span className="flex h-5 w-7 items-center justify-center rounded-sm border border-dashed border-muted-foreground/60 group-hover:border-state-accent">
            <PlusGlassIcon size="0.9em" aria-hidden="true" />
          </span>
        </button>
      </div>
      {overflow.length + hidden.length > 0 ? (
        <DropdownMenu>
          <DropdownMenuTrigger
            render={
              <Button
                type="button"
                variant="ghost"
                size="sm"
                aria-label={t('tabs.more')}
              />
            }
          >
            <EllipsisGlassIcon size="1.4em" aria-hidden="true" />
          </DropdownMenuTrigger>
          <DropdownMenuContent>
            {overflow.map((id) => (
              <DropdownMenuItem
                key={id}
                onClick={() => {
                  onSelect(id)
                }}
              >
                {labelOf(id)}
              </DropdownMenuItem>
            ))}
            {overflow.length > 0 && hidden.length > 0 ? (
              <DropdownMenuSeparator />
            ) : null}
            {hidden.map((id) => (
              <DropdownMenuItem
                key={id}
                onClick={() => {
                  onShow(id)
                  onSelect(id)
                }}
              >
                {t('tabs.hiddenSuffix', { name: labelOf(id) })}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      ) : null}
    </div>
  )
}
