import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { BrandIcon } from '@/components/BrandIcon'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { toast } from '@/components/ui/toast'
import { formatAbsoluteTime, formatRelativeTime } from '@/lib/relativeTime'
import { useHubStepUp } from '../../../hooks/useHubStepUp'
import {
  isAlreadyActive,
  isDeploymentGone,
  isMissingGrant,
  previewRollback,
  useDeployments,
  useRollback,
  workersKey,
  type DeployKind,
  type Deployment,
  type PagesEnv,
} from '../../../queries/cloudflareWorkers'
import { chipClass } from '../r2/r2Model'
import { DeployStatus } from './DeployStatus'
import {
  deploymentWhat,
  deploymentWho,
  shortId,
  workersErrorMessage,
} from './workersModel'

const ENVS: readonly PagesEnv[] = ['production', 'preview']
const MAX_ROWS = 50

function Confirm({
  kind,
  name,
  target,
  canWrite,
  onBack,
  onDone,
}: Readonly<{
  kind: DeployKind
  name: string
  target: Deployment
  canWrite: boolean
  onBack: () => void
  onDone: () => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const rollback = useRollback()
  const [error, setError] = useState('')
  const stepUp = useHubStepUp('cloudflare', (e) =>
    setError(workersErrorMessage(e, t)),
  )
  const preview = useQuery({
    queryKey: [...workersKey, kind, name, 'rollback-preview', target.id],
    queryFn: () => previewRollback({ kind, name, deployment_id: target.id }),
    retry: false,
    gcTime: 0,
  })
  const rb = preview.data?.plan.rollback
  const apply = () => {
    setError('')
    void stepUp.run(async () => {
      await rollback.mutateAsync({ kind, name, deployment_id: target.id })
      toast.add({ type: 'success', title: t('workers.rolledBack') })
      onDone()
    }, preview.data?.step_up.reason)
  }
  return (
    <>
      <div className="grid gap-3 px-4 pb-4" aria-live="polite">
        {preview.isPending ? (
          <p className="text-xs text-muted-foreground">
            {t('workers.checking')}
          </p>
        ) : null}
        {preview.isError ? (
          <div role="alert" className="grid gap-2 text-sm">
            <p>{workersErrorMessage(preview.error, t)}</p>
            {isAlreadyActive(preview.error) ||
            isDeploymentGone(preview.error) ? null : (
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="w-fit"
                disabled={preview.isFetching}
                onClick={() => void preview.refetch()}
              >
                {t('workers.retry')}
              </Button>
            )}
          </div>
        ) : null}
        {rb ? (
          <section role="status" className="grid gap-2">
            <h3 className="flex items-center gap-2 text-xs font-medium">
              {t('workers.plan')}
              {preview.data?.critical ? (
                <Badge variant="destructive">{t('workers.critical')}</Badge>
              ) : null}
            </h3>
            <dl className="grid gap-0.5 text-xs">
              {(
                [
                  ['workers.from', rb.from],
                  ['workers.to', rb.to],
                ] as const
              ).map(([label, ref]) => (
                <div
                  key={label}
                  className="flex flex-wrap items-baseline justify-between gap-x-3 rounded-md bg-muted/60 px-2 py-1"
                >
                  <dt className="text-muted-foreground">{t(label)}</dt>
                  <dd className="break-all">
                    <span className="font-mono">{shortId(ref.id)}</span>{' '}
                    <span title={formatAbsoluteTime(ref.created_at)}>
                      {formatRelativeTime(ref.created_at)}
                    </span>
                  </dd>
                </div>
              ))}
            </dl>
            <p className="text-sm">
              {t('workers.planBody', { name: rb.target })}
            </p>
          </section>
        ) : null}
        {error ? (
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        ) : null}
      </div>
      <SheetFooter className="flex-row justify-end">
        <Button type="button" variant="ghost" onClick={onBack}>
          {t('workers.back')}
        </Button>
        <Button
          type="button"
          variant="destructive"
          disabled={!rb || !canWrite || rollback.isPending}
          onClick={apply}
        >
          {t('workers.rollbackConfirm')}
        </Button>
      </SheetFooter>
      {stepUp.dialog}
    </>
  )
}

export function DeploymentsSheet({
  kind,
  name,
  canWrite,
  writeReason,
  onClose,
}: Readonly<{
  kind: DeployKind
  name: string
  canWrite: boolean
  writeReason: string
  onClose: () => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const [env, setEnv] = useState<PagesEnv>('production')
  const [target, setTarget] = useState<Deployment | null>(null)
  const list = useDeployments(kind, name, env)
  const rows = (list.data?.deployments ?? []).slice(0, MAX_ROWS)
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="overflow-y-auto sm:max-w-lg">
        <SheetHeader>
          <SheetTitle className="flex items-center gap-2">
            <BrandIcon
              name={kind === 'workers' ? 'cloudflare' : 'cloudflare'}
              className="size-4"
            />
            <span className="font-mono break-all">{name}</span>
          </SheetTitle>
          <SheetDescription>{t('workers.sheetDesc')}</SheetDescription>
        </SheetHeader>
        {target ? (
          <Confirm
            kind={kind}
            name={name}
            target={target}
            canWrite={canWrite}
            onBack={() => setTarget(null)}
            onDone={() => {
              setTarget(null)
              void list.refetch()
            }}
          />
        ) : (
          <div className="grid gap-3 px-4 pb-4">
            {kind === 'pages' ? (
              <ul aria-label={t('workers.envLabel')} className="flex gap-1.5">
                {ENVS.map((e) => (
                  <li key={e}>
                    <button
                      type="button"
                      aria-pressed={env === e}
                      className={chipClass(env === e)}
                      onClick={() => setEnv(e)}
                    >
                      {t(`workers.env.${e}`)}
                    </button>
                  </li>
                ))}
              </ul>
            ) : null}
            {canWrite ? null : (
              <p className="text-xs text-muted-foreground">{writeReason}</p>
            )}
            {list.isPending ? <TableSkeleton columnCount={3} /> : null}
            {list.isError ? (
              <div role="alert" className="grid gap-2 text-sm">
                <p>
                  {isMissingGrant(list.error)
                    ? t('workers.noAccess')
                    : t('workers.deploymentsError')}
                </p>
                {isMissingGrant(list.error) ? null : (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="w-fit"
                    disabled={list.isFetching}
                    onClick={() => void list.refetch()}
                  >
                    {t('workers.retry')}
                  </Button>
                )}
              </div>
            ) : null}
            {list.data && rows.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                {t('workers.noDeployments')}
              </p>
            ) : null}
            {rows.length > 0 ? (
              <ul
                aria-label={t('workers.deployments')}
                className="grid gap-1.5"
              >
                {rows.map((d) => {
                  const previewRow = kind === 'pages' && env === 'preview'
                  return (
                    <li
                      key={d.id}
                      className="grid gap-1 rounded-lg bg-muted/40 px-3 py-2"
                    >
                      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs">
                        <span className="font-mono">{shortId(d.id)}</span>
                        <time
                          dateTime={d.created_at}
                          title={formatAbsoluteTime(d.created_at)}
                          className="text-muted-foreground"
                        >
                          {formatRelativeTime(d.created_at)}
                        </time>
                        <DeployStatus status={d.status} />
                        {d.active ? (
                          <Badge variant="success">{t('workers.active')}</Badge>
                        ) : (
                          <Button
                            type="button"
                            size="sm"
                            variant="outline"
                            className="ml-auto"
                            disabled={!canWrite || previewRow}
                            title={
                              previewRow
                                ? t('workers.previewNoRollback')
                                : undefined
                            }
                            onClick={() => setTarget(d)}
                          >
                            {t('workers.rollback')}
                          </Button>
                        )}
                      </div>
                      <p className="text-xs break-words text-muted-foreground">
                        <span className="font-mono">{deploymentWho(d)}</span>{' '}
                        {deploymentWhat(d)}
                      </p>
                    </li>
                  )
                })}
              </ul>
            ) : null}
          </div>
        )}
      </SheetContent>
    </Sheet>
  )
}

// ref: 283e47f5aef0
