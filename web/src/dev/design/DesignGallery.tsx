// DEV only: empty, filled, loading and error states of the fleet surfaces, driven by the scenario fixtures.
import { useMemo, useState, type ReactNode } from 'react'
import {
  SegmentedControl,
  type SegmentedOption,
} from '@/components/ui/segmented-control'
import { BrandIcon, isBrandIconName } from '@/components/BrandIcon'
import { NodesTable } from '@/components/NodesTable'
import { ConnectCompanion } from '@/components/nodes/ConnectCompanion'
import { BuildersGallery } from '@/components/builders/BuildersGallery'
import { buildScenario } from '../fixtures/scenarios'

type View = 'empty' | 'filled' | 'loading' | 'error'
const VIEWS: readonly SegmentedOption<View>[] = [
  { value: 'empty', label: 'Empty' },
  { value: 'filled', label: 'Filled' },
  { value: 'loading', label: 'Loading' },
  { value: 'error', label: 'Error' },
]

function Section({
  title,
  children,
  render,
}: {
  title: string
  children?: ReactNode
  render: (view: View) => ReactNode
}) {
  const [view, setView] = useState<View>('filled')
  return (
    <section aria-label={title} className="flex flex-col gap-3">
      <div className="flex items-center justify-between gap-3">
        <h2 className="text-base font-semibold text-foreground">{title}</h2>
        <SegmentedControl
          value={view}
          onValueChange={setView}
          options={VIEWS}
          aria-label={`${title} state`}
          className="w-72"
        />
      </div>
      {children}
      {render(view)}
    </section>
  )
}

function Skeleton({ rows }: { rows: number }) {
  return (
    <ul className="flex flex-col gap-2" aria-busy="true">
      {Array.from({ length: rows }, (_, i) => (
        <li
          key={i}
          className="h-14 rounded-lg bg-muted/40 motion-safe:animate-pulse"
        />
      ))}
    </ul>
  )
}

function Failure({ what }: { what: string }) {
  return (
    <p
      role="alert"
      className="rounded-lg border border-destructive/40 bg-destructive/10 p-3 text-sm text-destructive"
    >
      {what} could not be loaded (scenario error, status 500).
    </p>
  )
}

const noop = () => undefined

export function DesignGallery() {
  const empty = useMemo(() => buildScenario('empty'), [])
  const rich = useMemo(() => buildScenario('rich'), [])

  const serversTable = (nodes: typeof rich.nodes) => (
    <NodesTable
      nodes={nodes.map((n) => n.node)}
      usageByNodeId={new Map(nodes.map((n) => [n.node.id, n.usage]))}
      counts={
        new Map(nodes.map((n) => [n.node.id, n.node.resource_count ?? 0]))
      }
      onAdd={noop}
    />
  )

  return (
    <main className="mx-auto flex max-w-5xl flex-col gap-8 p-4">
      <h1 className="text-xl font-semibold text-foreground">
        Design states (dev only)
      </h1>

      <Section
        title={'Servers table'}
        render={(view) => {
          if (view === 'loading') return <Skeleton rows={3} />
          if (view === 'error') return <Failure what="Servers" />
          if (view === 'empty')
            return (
              <div className="flex flex-col gap-3">
                <h3 className="text-sm text-muted-foreground">0 servers</h3>
                {serversTable([])}
              </div>
            )
          return (
            <div className="flex flex-col gap-4">
              <h3 className="text-sm text-muted-foreground">1 server</h3>
              {serversTable(empty.nodes)}
              <h3 className="text-sm text-muted-foreground">5 servers</h3>
              {serversTable(rich.nodes.slice(0, 5))}
            </div>
          )
        }}
      />

      <Section
        title={'Connect more servers'}
        render={(view) =>
          view === 'loading' ? (
            <Skeleton rows={1} />
          ) : view === 'error' ? (
            <Failure what="Companion" />
          ) : (
            <div className="@container">
              <ConnectCompanion onAdd={noop} onCloud={noop} onPick={noop} />
            </div>
          )
        }
      />

      <Section
        title={'Builders'}
        render={(view) => {
          if (view === 'error') return <Failure what="Builders" />
          return (
            <div className="@container">
              <BuildersGallery
                builders={view === 'filled' ? rich.builders : []}
                loading={view === 'loading'}
                onAdd={noop}
              />
            </div>
          )
        }}
      />

      <Section
        title={'Cloud providers'}
        render={(view) => {
          if (view === 'loading') return <Skeleton rows={2} />
          if (view === 'error') return <Failure what="Providers" />
          const list = view === 'filled' ? rich.providers : empty.providers
          return (
            <ul className="grid grid-cols-2 gap-3 md:grid-cols-4">
              {list.map((p) => (
                <li
                  key={p.provider}
                  className="flex items-center gap-2 rounded-lg bg-card p-3 ring-1 ring-foreground/5"
                >
                  {isBrandIconName(p.provider) ? (
                    <BrandIcon name={p.provider} className="size-5" />
                  ) : null}
                  <span className="min-w-0 flex-1 truncate text-sm text-foreground">
                    {p.provider}
                  </span>
                  <span className="text-xs text-muted-foreground">
                    {p.connected ? 'connected' : 'not connected'}
                  </span>
                </li>
              ))}
            </ul>
          )
        }}
      />

      <Section
        title={'Kubernetes clusters'}
        render={(view) => {
          if (view === 'loading') return <Skeleton rows={2} />
          if (view === 'error') return <Failure what="Clusters" />
          const list = view === 'filled' ? rich.clusters : empty.clusters
          if (list.length === 0)
            return (
              <p className="rounded-lg bg-muted/30 p-4 text-sm text-muted-foreground">
                No clusters connected yet.
              </p>
            )
          return (
            <ul className="grid grid-cols-1 gap-3 md:grid-cols-3">
              {list.map((c) => (
                <li
                  key={c.name}
                  className="flex flex-col gap-1 rounded-lg bg-card p-3 ring-1 ring-foreground/5"
                >
                  <span className="flex items-center gap-2 text-sm text-foreground">
                    <BrandIcon name="kubernetes" className="size-4" />
                    <span className="min-w-0 truncate">{c.name}</span>
                  </span>
                  <span className="truncate text-xs text-muted-foreground">
                    {c.server}
                  </span>
                  <span className="text-xs text-muted-foreground">
                    {c.kind}, {c.last_check_class}
                  </span>
                </li>
              ))}
            </ul>
          )
        }}
      />
    </main>
  )
}
