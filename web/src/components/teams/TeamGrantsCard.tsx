import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { buttonVariants } from '@/components/ui/button'
import { ApiError } from '../../lib/apiError'
import { isGrantsUnavailable, useGrants } from '../../queries/cloudflareGrants'
import { useCloudflareZones } from '../../queries/cloudflareZones'
import {
  ActionChip,
  ExpiryChip,
  ScopeChip,
} from '../cloudflareHub/grants/GrantChips'

// Read-only view of what a team may do in Cloudflare; editing lives in the hub.
export default function TeamGrantsCard({
  teamId,
}: Readonly<{ teamId: string }>) {
  const { t } = useTranslation('cloudflareHub')
  const q = useGrants({ teamId })
  const zones = useCloudflareZones(q.isSuccess)
  const [now] = useState(() => Date.now())
  if (q.isPending) return null
  if (q.isError) {
    const hidden =
      isGrantsUnavailable(q.error) ||
      (q.error instanceof ApiError && q.error.status === 403)
    return hidden ? null : (
      <p role="alert" className="text-sm text-destructive">
        {t('grants.loadError')}
      </p>
    )
  }
  const tierOf = (name: string) =>
    q.data.actions.find((a) => a.name === name)?.tier ?? 'read'
  return (
    <section
      aria-label={t('teamGrants.title')}
      className="grid gap-2 rounded-lg bg-muted/50 p-3"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-medium">{t('teamGrants.title')}</h3>
        <a
          href="/hubs/cloudflare?tab=grants"
          className={buttonVariants({ variant: 'outline', size: 'sm' })}
        >
          {t('teamGrants.manage')}
        </a>
      </div>
      {q.data.grants.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('teamGrants.empty')}</p>
      ) : (
        <ul className="grid gap-2">
          {q.data.grants.map((g) => (
            <li
              key={g.id}
              className="flex flex-wrap items-center gap-1.5 rounded-md bg-background p-2"
            >
              <ScopeChip scope={g.scope} zones={zones.data?.zones ?? []} />
              {g.actions.map((a) => (
                <ActionChip key={a} name={a} tier={tierOf(a)} />
              ))}
              <ExpiryChip expiresAt={g.expires_at} now={now} />
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

// ref: 0628b054170a
