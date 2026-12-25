import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'

/** Switches the Deployments page between deploys and open previews. */
export function DeploymentsViewSwitch({ previews }: { previews: boolean }) {
  const { t } = useTranslation('previews')
  const items = [
    { key: 'deploys', active: !previews, search: {} },
    {
      key: 'previews',
      active: previews,
      search: { view: 'previews' as const },
    },
  ]
  return (
    <nav aria-label={t('overview.switch.label')} className="flex gap-1">
      {items.map((item) => (
        <Link
          key={item.key}
          to="/deployments"
          search={item.search}
          aria-current={item.active ? 'true' : undefined}
          className={cn(
            'rounded-md px-3 py-1 text-sm outline-none focus-visible:ring-2 focus-visible:ring-ring/60',
            item.active
              ? 'bg-muted font-medium text-foreground'
              : 'text-muted-foreground hover:text-foreground',
          )}
        >
          {t(`overview.switch.${item.key}`)}
        </Link>
      ))}
    </nav>
  )
}

// ref: d422ec41dcf9
