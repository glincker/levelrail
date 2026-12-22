import { lazy, Suspense } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CloudGlassIcon,
  ServerGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { LiftCheck } from '@/components/ui/lift-check'
import { formatBytes } from '../../lib/format'
import { usePlacementNodes } from './usePlacementNodes'
import {
  AUTO_NODE,
  backupReadiness,
  ineligibleReason,
  minFreeDiskPercent,
  pickAutoNode,
  type BackupSetup,
  type PlacementKind,
  type PlacementNode,
} from './placementPick'
import { formatCpuNumber } from '../../lib/cpuAlerts'
import { ClipReveal } from '@/components/ui/ClipReveal'

// Cloud and datacenter panels pull in provider queries and the join flow,
// so they load only when one of those two choices is picked.
const PlacementCloud = lazy(() =>
  import('./PlacementCloud').then((m) => ({ default: m.PlacementCloud })),
)
const PlacementHost = lazy(() =>
  import('./PlacementCloud').then((m) => ({ default: m.PlacementHost })),
)
const AddNodeWizard = lazy(() =>
  import('../AddNodeWizard').then((m) => ({ default: m.AddNodeWizard })),
)

const CARD = 'glinr-lift text-left outline-none'

const KINDS: readonly {
  id: PlacementKind
  Icon: typeof ServerGlassIcon
}[] = [
  { id: 'local', Icon: ServerGlassIcon },
  { id: 'node', Icon: ServerGlassIcon },
  { id: 'cloud', Icon: CloudGlassIcon },
  { id: 'host', Icon: TerminalGlassIcon },
]

function Hint({ children }: Readonly<{ children: React.ReactNode }>) {
  return <p className="text-xs text-muted-foreground">{children}</p>
}

// Memory, CPU type and backup readiness, shared by every server choice.
function useServerFacts(backup: BackupSetup) {
  const { t } = useTranslation('dbPlacement')
  return (n: PlacementNode): string[] => {
    const facts = [
      n.memoryFreeBytes === undefined
        ? t('memoryUnknown')
        : t(n.memoryIsUnreserved ? 'memoryUnreserved' : 'memoryFree', {
            free: formatBytes(n.memoryFreeBytes),
          }),
      n.cpuArch ? t('cpu', { arch: n.cpuArch }) : t('cpuUnknown'),
    ]
    const readiness = backupReadiness(n, backup)
    if (readiness) facts.push(t(`backup.${readiness}`))
    return facts
  }
}

export function Placement({
  kind,
  nodeId,
  onKind,
  onNode,
  needBytes = 0,
  backup = 'unknown',
}: Readonly<{
  needBytes?: number
  backup?: BackupSetup
  kind: PlacementKind
  nodeId: string
  onKind: (kind: PlacementKind) => void
  onNode: (id: string) => void
}>) {
  const { t } = useTranslation('dbPlacement')
  const nodes = usePlacementNodes()
  const local = nodes.find((n) => n.isLocal)
  const others = nodes.filter((n) => !n.isLocal)
  const auto = pickAutoNode(nodes, minFreeDiskPercent(), needBytes)
  const localReason = local
    ? ineligibleReason(local, minFreeDiskPercent(), needBytes)
    : null
  const chosen = nodes.find((n) => n.id === nodeId)

  const summary =
    kind === 'local'
      ? t('summary.local', {
          name: local?.name ?? t('kinds.local.title'),
        })
      : kind === 'node'
        ? nodeId === AUTO_NODE
          ? auto
            ? t('summary.auto', { name: auto.name })
            : t('autoNone')
          : t('summary.node', { name: chosen?.name ?? '' })
        : t(`summary.${kind}`)

  return (
    <section className="min-w-0 space-y-2">
      <h3 className="text-sm font-medium">{t('title')}</h3>
      <div
        role="radiogroup"
        aria-label={t('title')}
        className="grid min-w-0 grid-cols-1 gap-2 min-[480px]:grid-cols-2"
      >
        {KINDS.map(({ id, Icon }) => {
          const blocked = id === 'local' ? localReason : null
          const note = blocked ? t(`reasons.${blocked}`) : t(`kinds.${id}.note`)
          return (
            <button
              key={id}
              type="button"
              role="radio"
              disabled={blocked !== null}
              aria-checked={kind === id}
              data-selected={kind === id}
              onClick={() => {
                onKind(id)
              }}
              className={cn(
                CARD,
                'flex min-w-0 items-center gap-3 p-2.5 disabled:cursor-not-allowed disabled:opacity-60',
              )}
            >
              {kind === id ? <LiftCheck /> : null}
              <Icon aria-hidden="true" className="size-6 shrink-0" />
              <span className="min-w-0">
                <span
                  className="block truncate text-sm font-medium"
                  title={t(`kinds.${id}.title`)}
                >
                  {t(`kinds.${id}.title`)}
                </span>
                <span className="block break-words text-xs text-muted-foreground">
                  {note}
                </span>
              </span>
            </button>
          )
        })}
      </div>

      {kind === 'local' ? <LocalDetail node={local} backup={backup} /> : null}
      {kind === 'node' ? (
        <ExistingNodes
          others={others}
          all={nodes}
          nodeId={nodeId}
          onNode={onNode}
          needBytes={needBytes}
          backup={backup}
        />
      ) : null}
      <Suspense fallback={null}>
        {kind === 'cloud' ? <PlacementCloud /> : null}
        {kind === 'host' ? <PlacementHost /> : null}
      </Suspense>
      <p
        data-testid="placement-summary"
        className="text-xs text-muted-foreground"
      >
        {summary}
      </p>
    </section>
  )
}

function LocalDetail({
  node,
  backup,
}: Readonly<{ node?: PlacementNode; backup: BackupSetup }>) {
  const { t } = useTranslation('dbPlacement')
  const facts = useServerFacts(backup)
  return (
    <Hint>
      {node?.diskFreeBytes === undefined
        ? t('localNoDisk', {
            name: node?.name ?? t('kinds.local.title'),
          })
        : t('local', {
            name: node.name,
            free: formatBytes(node.diskFreeBytes),
          })}
      {node ? <span className="block">{facts(node).join(' / ')}</span> : null}
    </Hint>
  )
}

export function ExistingNodes({
  others,
  all,
  nodeId,
  onNode,
  needBytes = 0,
  backup = 'unknown',
}: Readonly<{
  needBytes?: number
  backup?: BackupSetup
  others: readonly PlacementNode[]
  all: readonly PlacementNode[]
  nodeId: string
  onNode: (id: string) => void
}>) {
  const { t } = useTranslation('dbPlacement')
  const auto = pickAutoNode(all, minFreeDiskPercent(), needBytes)
  const facts = useServerFacts(backup)
  const nodeDetail = (n: PlacementNode): string => {
    const parts = [n.zone ?? n.region].filter(Boolean) as string[]
    parts.push(
      n.diskFreeBytes === undefined
        ? t('diskUnknown')
        : t('diskFree', { free: formatBytes(n.diskFreeBytes) }),
      ...facts(n),
    )
    if (n.cpuPercent !== undefined) {
      parts.push(t('load', { percent: formatCpuNumber(n.cpuPercent) }))
    }
    parts.push(t('workloads', { count: n.workloads }))
    return parts.join(' / ')
  }
  if (others.length === 0) {
    return (
      <div className="flex min-w-0 flex-wrap items-center justify-between gap-2 rounded-lg border border-dashed border-border p-2.5">
        <Hint>{t('noNodes')}</Hint>
        <Suspense fallback={null}>
          <AddNodeWizard triggerLabel={t('addNode')} />
        </Suspense>
      </div>
    )
  }
  return (
    <div
      role="radiogroup"
      aria-label={t('kinds.node.title')}
      className="min-w-0 space-y-1.5"
    >
      <NodeRow
        selected={nodeId === AUTO_NODE}
        onSelect={() => {
          onNode(AUTO_NODE)
        }}
        title={t('auto')}
        detail={auto ? t('autoPick', { name: auto.name }) : t('autoNone')}
      />
      {all.map((n) => {
        const reason = ineligibleReason(n, minFreeDiskPercent(), needBytes)
        return (
          <NodeRow
            key={n.id}
            selected={nodeId === n.id}
            disabled={reason !== null}
            onSelect={() => {
              onNode(n.id)
            }}
            title={n.name}
            detail={nodeDetail(n)}
            reason={reason ? t(`reasons.${reason}`) : undefined}
          />
        )
      })}
      <Suspense fallback={null}>
        <AddNodeWizard triggerLabel={t('addNode')} />
      </Suspense>
    </div>
  )
}

function NodeRow({
  selected,
  disabled = false,
  onSelect,
  title,
  detail,
  reason,
}: Readonly<{
  selected: boolean
  disabled?: boolean
  onSelect: () => void
  title: string
  detail: string
  reason?: string
}>) {
  return (
    <button
      type="button"
      role="radio"
      aria-checked={selected}
      data-selected={selected}
      disabled={disabled}
      onClick={onSelect}
      className={cn(
        CARD,
        'flex w-full min-w-0 flex-col items-start gap-0.5 px-3 py-2 disabled:cursor-not-allowed disabled:opacity-60',
      )}
    >
      {selected ? <LiftCheck /> : null}
      <span className="max-w-full truncate text-sm font-medium">
        <ClipReveal text={title} />
        {title}
      </span>
      <span className="min-w-0 break-words text-xs text-muted-foreground">
        {reason ?? detail}
      </span>
    </button>
  )
}
