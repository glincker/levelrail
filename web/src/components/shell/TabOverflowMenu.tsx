import { useTranslation } from 'react-i18next'
import { ChevronDownIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuLinkItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'

export const TAB_CLASS =
  'flex shrink-0 items-center gap-1.5 whitespace-nowrap border-b-2 px-3 py-2 text-sm font-medium'
export const MORE_CLASS = `${TAB_CLASS} -mb-px border-transparent text-muted-foreground hover:text-foreground`

export interface OverflowEntry {
  key: string
  label: string
  render: React.ReactElement
}

/** Collapsed tabs that did not fit the strip; a menu of real links. */
export function TabOverflowMenu({
  entries,
  focusClass,
}: {
  entries: readonly OverflowEntry[]
  focusClass: string
}) {
  const { t } = useTranslation('common')
  if (entries.length === 0) return null
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        data-slot="tab-overflow"
        className={cn(MORE_CLASS, 'cursor-default', focusClass)}
      >
        {t('appTabs.more')}
        <ChevronDownIcon size={14} aria-hidden="true" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="min-w-44">
        {entries.map((e) => (
          <DropdownMenuLinkItem key={e.key} render={e.render}>
            {e.label}
          </DropdownMenuLinkItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

// ref: 6656138a123c
