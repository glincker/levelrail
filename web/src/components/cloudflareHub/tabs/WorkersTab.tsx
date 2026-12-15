import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BrandIcon } from '@/components/BrandIcon'
import { TemplateLogo } from '@/components/TemplateLogo'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { useCloudflareCan } from '../../../queries/cloudflareGrants'
import {
  isMissingGrant,
  isWorkersUnavailable,
  useWorkers,
  type DeployKind,
  type WorkersSource,
} from '../../../queries/cloudflareWorkers'
import type { CloudflareTabProps } from '../tabRegistry'
import { DeploymentsSheet } from '../workers/DeploymentsSheet'
import { PagesRow, WorkerRow } from '../workers/WorkerRow'

const SOURCE_KEY = {
  unavailable: 'workers.source.unavailable',
  forbidden: 'workers.source.forbidden',
  not_connected: 'workers.source.notConnected',
} as const satisfies Record<Exclude<WorkersSource, 'ok'>, string>

const WRITE = 'cloudflare.workers.write'
const SCOPE = 'account/area:workers'

export default function WorkersTab({ canWrite }: CloudflareTabProps) {
  const { t } = useTranslation('cloudflareHub')
  const data = useWorkers()
  const hasGrant = useCloudflareCan(WRITE, SCOPE)
  const [open, setOpen] = useState<{ kind: DeployKind; name: string } | null>(
    null,
  )
  if (data.isPending) return <TableSkeleton columnCount={3} />
  if (data.isError) {
    if (isWorkersUnavailable(data.error))
      return (
        <EmptyState
          icon={<BrandIcon name="cloudflare" className="size-6" />}
          title={t('workers.unavailable')}
          description={t('workers.unavailableBody')}
        />
      )
    return isMissingGrant(data.error) ? (
      <p role="status" className="text-sm text-muted-foreground">
        {t('workers.noAccess')}
      </p>
    ) : (
      <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
        <span>{t('workers.loadError')}</span>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => void data.refetch()}
        >
          {t('workers.retry')}
        </Button>
      </div>
    )
  }
  const { workers, pages, sources } = data.data
  const workersSource = sources.workers ?? sources.cloudflare
  const pagesSource = sources.pages ?? sources.cloudflare
  const writable = canWrite && hasGrant
  const reason = canWrite ? t('workers.needsGrant') : t('workers.readOnly')
  return (
    <div className="grid gap-4">
      <section aria-label={t('workers.workersTitle')} className="grid gap-2">
        <h2 className="flex items-center gap-2 text-sm font-semibold">
          <TemplateLogo
            id="cloudflare-workers"
            className="size-4"
            fallback={
              <TemplateLogo
                id="cloudflare-pages"
                className="size-4"
                fallback={<BrandIcon name="cloudflare" className="size-4" />}
              />
            }
          />
          {t('workers.workersTitle')}
        </h2>
        {workersSource === 'ok' ? null : (
          <p role="status" className="text-sm text-muted-foreground">
            {t(SOURCE_KEY[workersSource])}
          </p>
        )}
        {workers.length === 0 ? (
          workersSource === 'ok' ? (
            <p className="text-sm text-muted-foreground">
              {t('workers.emptyWorkers')}
            </p>
          ) : null
        ) : (
          <ul className="grid gap-2">
            {workers.map((w) => (
              <WorkerRow
                key={w.name}
                worker={w}
                onOpen={() => setOpen({ kind: 'workers', name: w.name })}
              />
            ))}
          </ul>
        )}
      </section>
      <section aria-label={t('workers.pagesTitle')} className="grid gap-2">
        <h2 className="flex items-center gap-2 text-sm font-semibold">
          <BrandIcon name="cloudflare" className="size-4" />
          {t('workers.pagesTitle')}
        </h2>
        {pagesSource === 'ok' ? null : (
          <p role="status" className="text-sm text-muted-foreground">
            {t(SOURCE_KEY[pagesSource])}
          </p>
        )}
        {pages.length === 0 ? (
          pagesSource === 'ok' ? (
            <p className="text-sm text-muted-foreground">
              {t('workers.emptyPages')}
            </p>
          ) : null
        ) : (
          <ul className="grid gap-2">
            {pages.map((p) => (
              <PagesRow
                key={p.name}
                project={p}
                onOpen={() => setOpen({ kind: 'pages', name: p.name })}
              />
            ))}
          </ul>
        )}
      </section>
      {open ? (
        <DeploymentsSheet
          kind={open.kind}
          name={open.name}
          canWrite={writable}
          writeReason={reason}
          onClose={() => setOpen(null)}
        />
      ) : null}
    </div>
  )
}

// ref: fa65a25e1cf5
