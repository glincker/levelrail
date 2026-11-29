import { useTranslation } from 'react-i18next'
import { ServerGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import type { HubNode } from '../../queries/hub'

function NodeChip({ node }: Readonly<{ node: HubNode }>) {
  const { t } = useTranslation('hub')
  const drivers = node.drivers ?? []
  return (
    <li
      data-testid="hub-node"
      className="flex shrink-0 flex-wrap items-center gap-1.5 rounded-lg border border-border bg-card px-2.5 py-1.5"
    >
      <ServerGlassIcon
        className="size-4 text-muted-foreground"
        aria-hidden="true"
      />
      <span className="text-sm font-medium">{node.name}</span>
      <span className="text-xs text-muted-foreground">
        {t('nodes.slots', { used: node.slots_used, total: node.slots_total })}
      </span>
      {node.waiting > 0 ? (
        <Badge variant="muted">
          {t('nodes.waiting', { count: node.waiting })}
        </Badge>
      ) : null}
      {drivers.map((d) => (
        <Badge key={d} variant="outline">
          {d}
        </Badge>
      ))}
      {node.elastic ? (
        <Badge variant="muted">{t('nodes.elastic')}</Badge>
      ) : null}
      {node.picked ? <Badge variant="accent">{t('nodes.picked')}</Badge> : null}
    </li>
  )
}

/** Build nodes as a horizontal strip, the same chips the build engines card uses. */
export function HubNodes({ nodes }: Readonly<{ nodes: readonly HubNode[] }>) {
  const { t } = useTranslation('hub')
  return (
    <section aria-label={t('nodes.title')} className="flex flex-col gap-1.5">
      <h2 className="text-sm font-semibold">{t('nodes.title')}</h2>
      {nodes.length === 0 ? (
        <p className="text-xs text-muted-foreground">{t('nodes.none')}</p>
      ) : (
        <ul className="flex gap-2 overflow-x-auto pb-1">
          {nodes.map((n) => (
            <NodeChip key={n.id} node={n} />
          ))}
        </ul>
      )}
    </section>
  )
}
