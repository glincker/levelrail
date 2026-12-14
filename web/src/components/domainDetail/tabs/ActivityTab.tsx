import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { buttonVariants } from '@/components/ui/button'
import { formatDateTime } from '../../../lib/formatDate'
import type { DomainDetail } from '../../../types/domainDetail'
import { DetailCard } from '../parts'

export default function ActivityTab({ d }: Readonly<{ d: DomainDetail }>) {
  const { t } = useTranslation('domainDetail')
  const zone = d.cloudflare?.zone_id
  return (
    <DetailCard
      id="activity"
      title={t('activity.title')}
      action={
        zone ? (
          <Link
            to="/hubs/cloudflare"
            search={{ tab: 'activity', fzone: zone }}
            className={buttonVariants({ variant: 'ghost', size: 'xs' })}
          >
            {t('activity.all')}
          </Link>
        ) : undefined
      }
    >
      {d.activity.length === 0 ? (
        <p className="dd-muted">{t('activity.empty')}</p>
      ) : (
        <ol className="dd-timeline">
          {d.activity.map((row, i) => (
            <li key={row.id ?? i} className="dd-tl-item">
              <span>{row.summary ?? row.action}</span>
              <span className="dd-tl-meta">
                {row.actor ? `${row.actor} · ` : ''}
                {row.at ? (
                  <time dateTime={row.at}>{formatDateTime(row.at)}</time>
                ) : null}
              </span>
            </li>
          ))}
        </ol>
      )}
    </DetailCard>
  )
}

// ref: 8911293b46f7
