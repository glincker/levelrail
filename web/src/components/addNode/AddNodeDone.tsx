import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { RocketGlassIcon, ServerGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useAbilities } from '../../hooks/useAbilities'
import { useNodeListOptional } from '../../queries/nodes'
import { TruncatedText } from '@/components/ui/TruncatedText'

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
  const tone = online
    ? 'success'
    : node?.status === 'offline'
      ? 'destructive'
      : 'warning'
  const status = node?.status === 'offline' ? 'offline' : 'connecting'
  const canDeploy = can('deploy')
  const tap = 'max-sm:h-8 max-sm:min-h-8'

  return (
    <section
      aria-labelledby="add-node-done-title"
      className="flex flex-col gap-3 rounded-lg border bg-card p-3 shadow-sm"
    >
      <div className="flex items-center gap-2">
        <ServerGlassIcon className="size-5 shrink-0" aria-hidden="true" />
        <h3 id="add-node-done-title" className="text-sm font-medium">
          {t('done.title')}
        </h3>
        {name ? (
          <TruncatedText
            as="span"
            text={name}
            className="truncate text-sm text-muted-foreground"
          />
        ) : null}
        <Badge variant={tone} className="ml-auto" role="status">
          {online ? t('done.online') : t(`done.${status}`)}
        </Badge>
      </div>
      <p className="text-sm text-muted-foreground">
        {online ? t('done.readyLine') : t('done.connectingLine')}
      </p>
      <div className="flex flex-wrap items-center justify-end gap-2">
        {id ? (
          <Link
            to="/nodes/$id"
            params={{ id }}
            onClick={onClose}
            className={cn(buttonVariants({ variant: 'outline' }), tap)}
          >
            {t('done.open')}
          </Link>
        ) : (
          <Link
            to="/nodes"
            onClick={onClose}
            className={cn(buttonVariants({ variant: 'outline' }), tap)}
          >
            {t('done.open')}
          </Link>
        )}
        {canDeploy ? (
          id && online ? (
            <Link
              to="/apps/new"
              search={{ node: id }}
              onClick={onClose}
              className={cn(buttonVariants(), tap)}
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
