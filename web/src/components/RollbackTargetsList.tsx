import { EmptyState } from '@/components/ui/empty-state'
import { useTranslation } from 'react-i18next'
import { PinGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { SectionTitle } from '@/components/ui/typography'
import { RelativeTime } from '@/components/kit/RelativeTime'
import { useRollbackTargets } from '../queries/deployGate'
import { RollbackTargetBadge } from './RollbackTargetBadge'

/** RollbackTargetsList shows the releases pinned so image cleanup can never remove them. */
export function RollbackTargetsList({ appName }: { appName: string }) {
  const { t } = useTranslation('deploySafety')
  const { data: targets } = useRollbackTargets(appName)

  return (
    <section className="space-y-2" aria-label={t('targets.title')}>
      <SectionTitle as="h3">{t('targets.title')}</SectionTitle>
      {!targets || targets.length === 0 ? (
        <EmptyState
          kind="no-results"
          icon={<PinGlassIcon className="size-5" aria-hidden="true" />}
          title={t('targets.emptyTitle')}
          description={t('targets.empty')}
        />
      ) : (
        <ul className="divide-y divide-border rounded-lg border border-border">
          {targets.map((target) => (
            <li
              key={target.deploy_id}
              className="flex flex-wrap items-center gap-2 px-3 py-2 text-sm"
            >
              <PinGlassIcon
                className="size-5 text-muted-foreground"
                aria-hidden="true"
              />
              <span className="font-mono text-xs break-all">
                {target.image}
              </span>
              {target.live ? (
                <Badge variant="success">{t('targets.live')}</Badge>
              ) : null}
              <RollbackTargetBadge target={target} />
              <span className="ml-auto text-xs text-muted-foreground">
                {target.deploy_id} &middot;{' '}
                <RelativeTime at={target.pinned_at} />
              </span>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
