import { lazy, Suspense, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { EllipsisGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLinkItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { toast } from '@/components/ui/toast'
import { BrandBadge } from '../brand/BrandBadge'
import { ZoneFavicon } from '../cloudflareHub/zonePicker/ZoneFavicon'
import { DetachHost } from '../domainAttach/DomainAttachActions'
import type { ItemState } from '../../lib/domainDetailChecks'
import {
  DOMAIN_PENDING_TIMEOUT_MS,
  domainDetailKeys,
  useStalled,
} from '../../queries/domainDetail'
import { useStartSync } from '../../queries/cloudflareInventory'
import type { DomainDetail } from '../../types/domainDetail'
import { StateDot } from './parts'
import { useDomainUrl } from '../overview/useAppUrl'

const Attach = lazy(() =>
  import('../domainAttach/AttachDialog').then((m) => ({
    default: m.AttachDialog,
  })),
)

export function DomainHeader({
  d,
  overall,
}: Readonly<{ d: DomainDetail; overall: ItemState }>) {
  const { t } = useTranslation('domainDetail')
  const qc = useQueryClient()
  const stalled = useStalled(d.meta.pending, DOMAIN_PENDING_TIMEOUT_MS)
  const sync = useStartSync()
  const toUrl = useDomainUrl()
  const [dialog, setDialog] = useState<'attach' | 'detach' | null>(null)
  const cf = d.cloudflare ?? null
  const siteUrl = d.app?.url || toUrl(d.hostname)
  const open = (
    <a
      href={siteUrl}
      target="_blank"
      rel="noreferrer"
      className={buttonVariants({
        variant: d.app ? 'default' : 'ghost',
        size: 'sm',
      })}
    >
      {t('actions.open')}
    </a>
  )
  return (
    <header className="dd-header">
      <ZoneFavicon
        zoneId={cf?.zone_id ?? ''}
        name={d.hostname}
        favicon={cf?.favicon}
        className="size-7"
      />
      <h1 className="dd-title">{d.hostname}</h1>
      {cf ? (
        <BrandBadge slug="cloudflare" />
      ) : (
        <Badge variant="muted">{t('source.levelrail')}</Badge>
      )}
      <span className="dd-chip">
        <StateDot state={overall} />
        {t(`overall.${overall}`)}
      </span>
      {d.meta.pending && !stalled ? (
        <Badge variant="info">{t('pendingChip')}</Badge>
      ) : null}
      {stalled ? (
        <span role="alert" className="flex items-center gap-2">
          <Badge variant="destructive">{t('pendingFailed')}</Badge>
          <Button
            type="button"
            size="xs"
            variant="outline"
            onClick={() => {
              void qc.resetQueries({
                queryKey: domainDetailKeys.one(d.hostname),
              })
            }}
          >
            {t('retry')}
          </Button>
        </span>
      ) : null}
      <div className="dd-actions">
        {d.app ? (
          open
        ) : (
          <Button type="button" size="sm" onClick={() => setDialog('attach')}>
            {t('actions.attach')}
          </Button>
        )}
        <DropdownMenu>
          <DropdownMenuTrigger
            render={
              <Button
                type="button"
                variant="outline"
                size="icon-sm"
                aria-label={t('actions.more')}
              />
            }
          >
            <EllipsisGlassIcon size="1.4em" />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            {d.app ? null : (
              <DropdownMenuLinkItem
                render={<a href={siteUrl} target="_blank" rel="noreferrer" />}
              >
                {t('actions.open')}
              </DropdownMenuLinkItem>
            )}
            {d.source !== 'levelrail' || cf ? (
              <DropdownMenuItem
                disabled={sync.isPending}
                onClick={() =>
                  sync.mutate(undefined, {
                    onError: (e) => {
                      toast.add({ title: e.message, type: 'error' })
                    },
                    onSuccess: () => {
                      void qc.invalidateQueries({
                        queryKey: domainDetailKeys.one(d.hostname),
                      })
                    },
                  })
                }
              >
                {t('actions.sync')}
              </DropdownMenuItem>
            ) : null}
            {cf ? (
              <DropdownMenuLinkItem
                render={
                  <Link
                    to="/hubs/cloudflare"
                    search={{ tab: 'zones', zone: cf.zone_id }}
                  />
                }
              >
                {t('actions.hub')}
              </DropdownMenuLinkItem>
            ) : null}
            {d.app ? (
              <DropdownMenuItem onClick={() => setDialog('detach')}>
                {t('actions.detach')}
              </DropdownMenuItem>
            ) : null}
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      {dialog === 'attach' ? (
        <Suspense fallback={null}>
          <Attach hostname={d.hostname} onClose={() => setDialog(null)} />
        </Suspense>
      ) : null}
      {dialog === 'detach' && d.app ? (
        <DetachHost
          appId={d.app.id}
          hostname={d.hostname}
          onClose={() => setDialog(null)}
        />
      ) : null}
    </header>
  )
}

// ref: b6f382ba1b84
