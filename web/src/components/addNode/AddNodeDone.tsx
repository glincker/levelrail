import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { useContext, useEffect } from 'react'
import { RocketGlassIcon, ServerGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { useNodeOnboarding } from '../../queries/nodeOnboarding'
import { useAbilities } from '../../hooks/useAbilities'
import { useNodeListOptional } from '../../queries/nodes'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { MapReturnContext } from './mapReturn'

/**
 * One finish step for every Add server method. The status comes from the
 * nodes query, so a server that is still joining reads as connecting.
 */
export function AddNodeDone({
  nodeId,
  nodeName,
  onClose,
}: {
  nodeId?: string
  nodeName?: string
  onClose: () => void
}) {
  const { t } = useTranslation('nodePlugins')
  const tl = useUntypedNamespaceT('liftNode')
  const { can } = useAbilities()
  const { data } = useNodeListOptional()
  const list = Array.isArray(data) ? data : []
  // An id match wins so a same named older node never takes over the card.
  const node =
    (nodeId ? list.find((n) => n.id === nodeId) : undefined) ??
    (nodeId || !nodeName ? undefined : list.find((n) => n.name === nodeName))
  const id = node?.id ?? nodeId
  const name = node?.name ?? nodeName ?? ''
  const online = node?.status === 'online'
  // With neither an id nor a name there is no server to watch.
  const untracked = !nodeId && !nodeName
  const onboarding = useNodeOnboarding(id).data
  const preflight = onboarding?.reported ? onboarding.summary : undefined
  const tone = online
    ? 'success'
    : node?.status === 'offline'
      ? 'destructive'
      : 'warning'
  const status = node?.status === 'offline' ? 'offline' : 'connecting'
  const canDeploy = can('deploy')
  const tap = 'max-sm:h-8 max-sm:min-h-8'
  const map = useContext(MapReturnContext)
  const leave = map?.leave ?? onClose
  const arrive = map?.arrive
  const arriving = id ?? nodeName
  const deployVariant = map ? 'outline' : 'default'
  useEffect(() => {
    if (arriving) arrive?.(arriving)
  }, [arrive, arriving])

  return (
    <section
      aria-labelledby="add-node-done-title"
      className="flex flex-col gap-3 rounded-lg border bg-card p-3 shadow-sm"
    >
      <div className="flex items-center gap-2">
        <ServerGlassIcon className="size-5 shrink-0" aria-hidden="true" />
        <h3 id="add-node-done-title" className="text-sm font-medium">
          {t(untracked ? 'done.untrackedTitle' : 'done.title')}
        </h3>
        {name ? (
          <TruncatedText
            as="span"
            text={name}
            className="truncate text-sm text-muted-foreground"
          />
        ) : null}
        {untracked ? null : (
          <Badge variant={tone} className="ml-auto" role="status">
            {online ? t('done.online') : t(`done.${status}`)}
          </Badge>
        )}
      </div>
      <p className="text-sm text-muted-foreground">
        {untracked
          ? t('done.untrackedLine')
          : online
            ? t('done.readyLine')
            : t('done.connectingLine')}
      </p>
      {preflight ? (
        <p className="text-sm">
          {tl('doneSummary', {
            pass: preflight.pass,
            warn: preflight.warn,
            fail: preflight.fail,
          })}
        </p>
      ) : null}
      <div className="flex flex-wrap items-center justify-end gap-2">
        {id && preflight && preflight.fail > 0 ? (
          <Link
            to="/nodes/$id"
            params={{ id }}
            onClick={leave}
            className={cn(buttonVariants({ variant: 'outline' }), tap)}
          >
            {tl('fixProblems')}
          </Link>
        ) : null}
        {canDeploy && online ? (
          <Link
            to="/apps"
            onClick={leave}
            className={cn(buttonVariants({ variant: 'outline' }), tap)}
          >
            {tl('moveHere')}
          </Link>
        ) : null}
        {id ? (
          <Link
            to="/nodes/$id"
            params={{ id }}
            onClick={leave}
            className={cn(buttonVariants({ variant: 'outline' }), tap)}
          >
            {t('done.open')}
          </Link>
        ) : (
          <Link
            to="/nodes"
            onClick={leave}
            className={cn(buttonVariants({ variant: 'outline' }), tap)}
          >
            {t('done.open')}
          </Link>
        )}
        {map ? (
          <Button type="button" onClick={onClose} className={tap}>
            {t('done.back')}
          </Button>
        ) : null}
        {canDeploy && !untracked ? (
          id && online ? (
            <Link
              to="/apps/new"
              search={{ node: id }}
              onClick={leave}
              className={cn(buttonVariants({ variant: deployVariant }), tap)}
            >
              <RocketGlassIcon aria-hidden="true" />
              {t('done.deploy')}
            </Link>
          ) : (
            <span className="flex items-center gap-2">
              <span
                id="add-node-done-reason"
                className="text-xs text-muted-foreground"
              >
                {t('done.deployWaiting')}
              </span>
              <Button
                type="button"
                variant={deployVariant}
                disabled
                aria-describedby="add-node-done-reason"
                className={tap}
              >
                <RocketGlassIcon aria-hidden="true" />
                {t('done.deploy')}
              </Button>
            </span>
          )
        ) : null}
      </div>
    </section>
  )
}

// ref: 21e291d3193d
