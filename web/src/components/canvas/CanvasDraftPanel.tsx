import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import type { ProjectTopologyGraph } from '../../types/projectTopology'
import { ConnectForm } from './CanvasForms'

// Cap the connection list so a very large project never renders a long column.
const MAX_CONNECTIONS_SHOWN = 50

export function CanvasDraftPanel({
  graph,
  onConnect,
  onDisconnect,
}: {
  graph: ProjectTopologyGraph
  onConnect: (app: string, database: string, envVar: string) => void
  onDisconnect: (app: string, database: string) => void
}) {
  const t = useUntypedNamespaceT('canvas')
  const labelOf = new Map(graph.nodes.map((n) => [n.id, n.label]))
  const apps = graph.nodes
    .filter((n) => n.kind === 'app' && !n.removed)
    .map((n) => n.label)
  const databases = graph.nodes
    .filter((n) => n.kind === 'database' && !n.removed)
    .map((n) => n.label)
  const bindings = graph.edges.filter((e) => e.kind === 'database_binding')
  const existing = bindings.map(
    (e) => `${labelOf.get(e.from) ?? e.from}>${labelOf.get(e.to) ?? e.to}`,
  )
  const shown = bindings.slice(0, MAX_CONNECTIONS_SHOWN)

  return (
    <div className="space-y-5 text-sm">
      <section aria-labelledby="canvas-connect-heading" className="space-y-2">
        <h2 id="canvas-connect-heading" className="font-medium">
          {t('connect.title')}
        </h2>
        <ConnectForm
          apps={apps}
          databases={databases}
          existing={existing}
          onConnect={onConnect}
        />
      </section>

      <section aria-labelledby="canvas-conn-heading" className="space-y-2">
        <h2 id="canvas-conn-heading" className="font-medium">
          {t('connections.title')}
        </h2>
        {bindings.length === 0 ? (
          <p className="text-xs text-muted-foreground">
            {t('connections.none')}
          </p>
        ) : (
          <ul className="space-y-1">
            {shown.map((e) => {
              const app = labelOf.get(e.from) ?? e.from
              const database = labelOf.get(e.to) ?? e.to
              return (
                <li
                  key={`${e.from}>${e.to}`}
                  className="flex items-center justify-between gap-2"
                >
                  <span className="min-w-0 truncate">
                    {app} {'->'} {database}
                  </span>
                  <Button
                    type="button"
                    size="icon-sm"
                    variant="ghost"
                    aria-label={t('connections.remove', { app, database })}
                    onClick={() => onDisconnect(app, database)}
                  >
                    <XGlassIcon size="1.4em" aria-hidden="true" />
                  </Button>
                </li>
              )
            })}
          </ul>
        )}
        {bindings.length > shown.length ? (
          <p className="text-xs text-muted-foreground">
            {t('connections.more', {
              shown: shown.length,
              total: bindings.length,
            })}
          </p>
        ) : null}
      </section>

      <section className="rounded-lg border border-border p-3">
        <h2 className="text-xs font-medium">{t('limits.title')}</h2>
        <p className="mt-1 text-xs text-muted-foreground">{t('limits.body')}</p>
      </section>
    </div>
  )
}
