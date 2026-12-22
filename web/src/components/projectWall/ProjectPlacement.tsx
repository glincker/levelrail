import { useTranslation } from 'react-i18next'
import { brandSurfaceClass } from '../../lib/engineBrand'
import { formatMoney } from '../../lib/usageFormat'
import { cn } from '../../lib/utils'
import { BrandIcon } from '../BrandIcon'
import { costOf, footprintOf, type BoardData } from './boardData'

export function ProjectPlacement({
  projectId,
  data,
}: {
  projectId: string
  data: BoardData
}) {
  const { t, i18n } = useTranslation('projectWall')
  const { servers, clouds } = data.ready
    ? footprintOf(data.nodes, data.apps, data.databases, projectId)
    : { servers: 0, clouds: [] }
  const cost = costOf(data.costs, projectId)
  if (servers === 0 && !cost) return null
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
      {clouds.length > 0 ? (
        <span className="flex items-center gap-1.5">
          {clouds.map((c) => (
            <span
              key={c.provider}
              role="img"
              aria-label={t('cloud', { cloud: c.provider })}
              title={c.provider}
              className="inline-flex"
            >
              <BrandIcon
                name={c.brand}
                className={cn('size-4', brandSurfaceClass(c.brand))}
                aria-hidden
              />
            </span>
          ))}
        </span>
      ) : null}
      {servers > 0 ? <span>{t('servers', { count: servers })}</span> : null}
      {cost ? (
        <span className="tabular-nums">
          {t('cost', {
            amount: formatMoney(cost.total, cost.currency),
            month: new Intl.DateTimeFormat(i18n.language, {
              month: 'short',
              timeZone: 'UTC',
            }).format(new Date(`${cost.month}-01T00:00:00Z`)),
          })}
        </span>
      ) : null}
    </div>
  )
}

// ref: 92cd55371d42
