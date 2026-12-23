import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ChevronRightGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Card } from '@/components/ui/card'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { cn } from '@/lib/utils'
import type {
  LabelledSettingsItem,
  LabelledSettingsSection,
} from '../../hooks/useSettingsNav'
import { BETA_FEATURES_PATH, lockedSearch } from '../../lib/experimental'
import { AREA_ICONS, AREA_TOP_COUNT, menuItems } from '../../lib/settingsAreas'

/** One settings page as a row; a page that is switched off opens its beta switch. */
export function SettingsItemLink({
  item,
  detailed = false,
  className,
}: Readonly<{
  item: LabelledSettingsItem
  detailed?: boolean
  className?: string
}>) {
  const { t } = useTranslation()
  const locked = item.locked && item.feature
  return (
    <Link
      to={locked ? BETA_FEATURES_PATH : item.to}
      search={locked && item.feature ? lockedSearch(item.feature) : undefined}
      data-locked={locked ? 'true' : undefined}
      className={cn(
        'flex min-h-8 min-w-0 items-center gap-2 rounded-md px-2 text-sm text-foreground outline-none hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring max-sm:min-h-11',
        detailed && 'items-start py-1.5',
        className,
      )}
    >
      <item.icon
        className={cn(
          'size-4 shrink-0 text-muted-foreground',
          detailed && 'mt-0.5',
        )}
      />
      <span className="min-w-0 flex-1">
        <span className="block">{item.title}</span>
        {detailed ? (
          <span className="block text-xs text-muted-foreground">
            {item.description}
          </span>
        ) : null}
      </span>
      {locked ? <Badge variant="muted">{t('shell.locked.badge')}</Badge> : null}
    </Link>
  )
}

/** An area of settings: its top pages when closed, every page with a short note when open. */
export function SettingsAreaCard({
  section,
  open,
  onToggle,
}: Readonly<{
  section: LabelledSettingsSection
  open: boolean
  onToggle: () => void
}>) {
  const { t } = useTranslation('settings')
  const Icon = AREA_ICONS[section.id]
  const items = menuItems(section.items)
  const top = items.filter((i) => !i.locked).slice(0, AREA_TOP_COUNT)
  const listId = `settings-list-${section.id}`
  return (
    <Card
      id={`settings-${section.id}`}
      className="scroll-mt-20 gap-1 p-2 max-sm:p-0.5"
    >
      <h2 className="text-sm font-medium">
        <button
          type="button"
          aria-expanded={open}
          aria-controls={listId}
          title={
            open ? t('nav.showLess') : t('nav.showAll', { count: items.length })
          }
          onClick={onToggle}
          className="flex min-h-9 w-full cursor-pointer items-center gap-2 rounded-md px-2 text-left outline-none hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring max-sm:min-h-11"
        >
          <Icon className="size-5 shrink-0" />
          <TruncatedText text={section.title} className="min-w-0 flex-1" />
          <span
            aria-hidden="true"
            className="text-xs font-normal text-muted-foreground tabular-nums"
          >
            {items.length}
          </span>
          <ChevronRightGlassIcon
            aria-hidden="true"
            className={cn(
              'size-4 shrink-0 text-muted-foreground transition-transform motion-reduce:transition-none',
              open && 'rotate-90',
            )}
          />
        </button>
      </h2>
      {/* Closed areas are one row on a phone, so all of them fit in one look. */}
      <ul id={listId} className={cn(!open && 'max-sm:hidden')}>
        {(open ? items : top).map((item) => (
          <li key={item.to}>
            <SettingsItemLink item={item} detailed={open} />
          </li>
        ))}
      </ul>
    </Card>
  )
}
