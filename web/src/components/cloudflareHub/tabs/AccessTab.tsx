import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CirclePlusGlassIcon, ShieldGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import {
  ACCESS_SCOPE,
  ACCESS_WRITE,
  isAccessNoGrant,
  isAccessUnavailable,
  useAccessApps,
  type AccessApp,
  type AccessSource,
} from '../../../queries/cloudflareAccess'
import { useCloudflareCan } from '../../../queries/cloudflareGrants'
import type { CloudflareTabProps } from '../tabRegistry'
import { AccessAppCard } from '../access/AccessAppCard'
import { AddAppSheet } from '../access/AddAppSheet'
import { DeleteAppSheet } from '../access/DeleteAppSheet'
import { EditAppSheet } from '../access/EditAppSheet'

type Modal =
  | { kind: 'none' }
  | { kind: 'add' }
  | { kind: 'edit'; app: AccessApp }
  | { kind: 'delete'; app: AccessApp }

const SOURCE_KEY = {
  unavailable: 'access.source.unavailable',
  forbidden: 'access.source.forbidden',
  not_connected: 'access.source.notConnected',
} as const satisfies Record<Exclude<AccessSource, 'ok' | 'not_set_up'>, string>

const ZERO_TRUST_URL = 'https://one.dash.cloudflare.com'

export default function AccessTab({ canWrite, focus }: CloudflareTabProps) {
  const { t } = useTranslation('cloudflareHub')
  const apps = useAccessApps()
  const hasGrant = useCloudflareCan(ACCESS_WRITE, ACCESS_SCOPE)
  const [modal, setModal] = useState<Modal>({ kind: 'none' })
  const close = () => setModal({ kind: 'none' })
  if (apps.isPending) return <TableSkeleton columnCount={3} />
  if (apps.isError) {
    if (isAccessUnavailable(apps.error)) return null
    return (
      <p className="text-sm text-muted-foreground">
        {isAccessNoGrant(apps.error)
          ? t('access.noAccess')
          : t('access.loadError')}
      </p>
    )
  }
  const { idps, sources } = apps.data
  // A deep link lists its app first.
  const list = [...apps.data.apps].sort(
    (a, b) => Number(b.id === focus?.id) - Number(a.id === focus?.id),
  )
  const source = sources.cloudflare
  if (source === 'not_set_up') {
    return (
      <EmptyState
        icon={<ShieldGlassIcon className="size-6" />}
        title={t('access.notSetUp')}
        description={t('access.notSetUpBody')}
        action={
          <Button
            type="button"
            size="sm"
            variant="outline"
            render={
              <a
                href={ZERO_TRUST_URL}
                target="_blank"
                rel="noreferrer noopener"
              />
            }
          >
            {t('access.openZeroTrust')}
          </Button>
        }
      />
    )
  }
  const writable = canWrite && hasGrant
  const reason = canWrite ? t('access.needsGrant') : t('r2.readOnly')
  return (
    <div className="grid gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm text-muted-foreground">
          {source === 'ok'
            ? t('access.summary', { count: list.length })
            : t(SOURCE_KEY[source])}
        </p>
        <div className="flex items-center gap-2">
          {writable ? null : (
            <span className="text-xs text-muted-foreground">{reason}</span>
          )}
          <Button
            type="button"
            size="sm"
            disabled={!writable}
            onClick={() => setModal({ kind: 'add' })}
          >
            <CirclePlusGlassIcon />
            {t('access.add')}
          </Button>
        </div>
      </div>
      {list.length === 0 ? (
        source === 'ok' ? (
          <EmptyState
            icon={<ShieldGlassIcon className="size-6" />}
            title={t('access.empty')}
            description={t('access.emptyBody')}
          />
        ) : null
      ) : (
        <ul aria-label={t('tabs.access')} className="grid gap-2">
          {list.map((a) => (
            <AccessAppCard
              key={a.id}
              app={a}
              idps={idps}
              canWrite={writable}
              writeReason={reason}
              onEdit={() => setModal({ kind: 'edit', app: a })}
              onDelete={() => setModal({ kind: 'delete', app: a })}
            />
          ))}
        </ul>
      )}
      {modal.kind === 'add' ? (
        <AddAppSheet idps={idps} onClose={close} />
      ) : null}
      {modal.kind === 'edit' ? (
        <EditAppSheet app={modal.app} idps={idps} onClose={close} />
      ) : null}
      {modal.kind === 'delete' ? (
        <DeleteAppSheet app={modal.app} onClose={close} />
      ) : null}
    </div>
  )
}

// ref: a082c2353b2d
