import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import {
  ChevronDownGlassIcon,
  ChevronUpGlassIcon,
  GripVerticalGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { Skeleton } from '@/components/ui/skeleton'
import { StatusBadge } from '@/components/ui/status-badge'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import {
  CONTROL_PLANE,
  initialOrder,
  moveId,
  payloadOrder,
} from '../../lib/buildPlacement'
import {
  useBuildPlacement,
  useSaveBuildPlacement,
  type BuildPlacement,
  type ControlPlanePolicy,
  type PlacementStatus,
} from '../../queries/buildRunners'
import { activeClient } from '../../lib/cliCommand'
import { Summary } from '@/components/ui/summary'
import { TruncatedText } from '@/components/ui/TruncatedText'

// Past this many rows the list defers rendering of off-screen rows.
const LONG_LIST = 50
const POLICIES: readonly ControlPlanePolicy[] = [
  'last_resort',
  'never',
  'allow',
]

const STATUS_STATE = {
  online: 'ready',
  offline: 'offline',
  sleeping: 'sleeping',
} as const satisfies Record<PlacementStatus, string>

// A disabled button cannot hold focus, so fall back to its sibling at the list edge.
function refocusMove(row: Element | null, dir: 'up' | 'down') {
  requestAnimationFrame(() => {
    const own = row?.querySelector<HTMLButtonElement>(`[data-move="${dir}"]`)
    const other = row?.querySelector<HTMLButtonElement>(
      `[data-move="${dir === 'up' ? 'down' : 'up'}"]`,
    )
    ;(own && !own.disabled ? own : other)?.focus()
  })
}

function PlacementForm({ data }: Readonly<{ data: BuildPlacement }>) {
  const { t } = useTranslation('deploys')
  const save = useSaveBuildPlacement()
  const nodes = data.nodes ?? []
  const byId = new Map(nodes.map((n) => [n.id, n]))
  const baseIds = initialOrder(nodes)
  const [ids, setIds] = useState<string[]>(baseIds)
  const [defaultNode, setDefaultNode] = useState(data.default_node)
  const [policy, setPolicy] = useState<ControlPlanePolicy>(
    data.control_plane_policy,
  )
  const [announce, setAnnounce] = useState('')
  const [dragId, setDragId] = useState<string | null>(null)

  const movable =
    policy === 'allow' ? ids : ids.filter((id) => id !== CONTROL_PLANE)
  const showCpLast = policy !== 'allow' && byId.has(CONTROL_PLANE)
  const order = payloadOrder(ids, policy)
  const dirty =
    JSON.stringify([order, defaultNode, policy]) !==
    JSON.stringify([
      payloadOrder(baseIds, data.control_plane_policy),
      data.default_node,
      data.control_plane_policy,
    ])
  const noBuildNode = !nodes.some(
    (n) => n.kind !== CONTROL_PLANE && n.status === 'online',
  )
  const defaultMissing = defaultNode !== '' && !byId.has(defaultNode)

  const relocate = (id: string, to: number) => {
    const from = movable.indexOf(id)
    if (from < 0 || to < 0 || to >= movable.length || from === to) return
    const nextMovable = moveId(movable, from, to)
    setIds(
      policy === 'allow'
        ? nextMovable
        : [...nextMovable, ...ids.filter((x) => x === CONTROL_PLANE)],
    )
    setAnnounce(
      t('buildPlacement.moved', {
        name: byId.get(id)?.name ?? id,
        position: to + 1,
        total: movable.length,
      }),
    )
  }

  const submit = (nextPolicy: ControlPlanePolicy) => {
    save.mutate(
      {
        order: payloadOrder(ids, nextPolicy),
        default_node: defaultNode,
        control_plane_policy: nextPolicy,
      },
      {
        onSuccess: () =>
          toast.add({ title: t('buildPlacement.saved'), type: 'success' }),
        onError: (err) =>
          toast.add({
            title: t('buildPlacement.saveFailed'),
            description: err.message,
            type: 'error',
          }),
      },
    )
  }

  const reset = () => {
    setIds(baseIds)
    setDefaultNode(data.default_node)
    setPolicy(data.control_plane_policy)
    setAnnounce('')
  }

  const policyText: Record<ControlPlanePolicy, [string, string]> = {
    last_resort: [
      t('buildPlacement.policyLast'),
      t('buildPlacement.policyLastHelp'),
    ],
    never: [
      t('buildPlacement.policyNever'),
      t('buildPlacement.policyNeverHelp'),
    ],
    allow: [
      t('buildPlacement.policyAllow'),
      t('buildPlacement.policyAllowHelp'),
    ],
  }
  const cliCommand = `${activeClient()} builds placement set --order ${order.join(',')} --default ${defaultNode || '""'} --control-plane ${policy}`
  const long = movable.length + (showCpLast ? 1 : 0) > LONG_LIST

  const renderRow = (id: string, index: number, fixed: boolean) => {
    const node = byId.get(id)
    if (!node) return null
    const isCp = node.kind === CONTROL_PLANE
    const free = Math.max(0, node.slots_total - node.slots_used)
    let note: string | null = null
    if (isCp) {
      if (!fixed) note = t('buildPlacement.controlPlaneNote')
      else if (policy === 'never') note = t('buildPlacement.controlPlaneNever')
      else note = t('buildPlacement.controlPlaneLast')
    }
    return (
      <li
        key={id}
        data-testid="placement-row"
        draggable={!fixed}
        onDragStart={() => setDragId(id)}
        onDragEnd={() => setDragId(null)}
        onDragOver={(e) => {
          if (dragId && !fixed) e.preventDefault()
        }}
        onDrop={() => {
          if (dragId && !fixed) relocate(dragId, index)
          setDragId(null)
        }}
        className={cn(
          'flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-border px-2 py-1.5 last:border-b-0',
          long &&
            '[contain-intrinsic-size:auto_3rem] [content-visibility:auto]',
          dragId === id && 'opacity-50',
          fixed && 'bg-muted/30',
        )}
      >
        <span
          aria-hidden="true"
          className={cn(
            'text-muted-foreground',
            fixed ? 'invisible' : 'cursor-grab',
          )}
          title={t('buildPlacement.dragHandle', { name: node.name })}
        >
          <GripVerticalGlassIcon className="size-4" />
        </span>
        <span className="w-6 text-sm text-muted-foreground tabular-nums">
          {fixed ? '' : index + 1}
        </span>
        <span className="min-w-0 flex-1">
          <span className="flex flex-wrap items-center gap-2">
            <TruncatedText
              as="span"
              text={node.name}
              className="truncate text-sm font-medium"
            />
            <Badge variant="muted">
              {t(`buildPlacement.kind.${node.kind}`)}
            </Badge>
            {!fixed && index === 0 ? (
              <Badge variant="accent">{t('buildPlacement.preferred')}</Badge>
            ) : null}
          </span>
          {note ? (
            <span className="block text-xs text-muted-foreground">{note}</span>
          ) : null}
        </span>
        <StatusBadge
          form="dot"
          state={STATUS_STATE[node.status]}
          label={t(`buildPlacement.status.${node.status}`)}
        />
        <span className="text-xs text-muted-foreground">
          {node.arch ? `${node.arch} · ` : ''}
          {t('buildPlacement.freeSlots', { count: free })}
        </span>
        {fixed ? null : (
          <span className="flex gap-1">
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              aria-label={t('buildPlacement.moveUp', { name: node.name })}
              disabled={index === 0 || save.isPending}
              data-move="up"
              onClick={(e) => {
                const row = e.currentTarget.closest('li')
                relocate(id, index - 1)
                refocusMove(row, 'up')
              }}
            >
              <ChevronUpGlassIcon aria-hidden="true" />
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              aria-label={t('buildPlacement.moveDown', { name: node.name })}
              disabled={index === movable.length - 1 || save.isPending}
              data-move="down"
              onClick={(e) => {
                const row = e.currentTarget.closest('li')
                relocate(id, index + 1)
                refocusMove(row, 'down')
              }}
            >
              <ChevronDownGlassIcon aria-hidden="true" />
            </Button>
          </span>
        )}
      </li>
    )
  }

  return (
    <div className="space-y-4">
      <ol
        aria-label={t('buildPlacement.listLabel')}
        className={cn(
          'rounded-lg border border-border',
          long && 'max-h-96 overflow-auto',
        )}
      >
        {movable.map((id, i) => renderRow(id, i, false))}
        {showCpLast ? renderRow(CONTROL_PLANE, movable.length, true) : null}
      </ol>
      <p role="status" aria-live="polite" className="sr-only">
        {announce}
      </p>

      <div className="grid gap-4 sm:grid-cols-2">
        <div className="space-y-1.5">
          <Label htmlFor="placement-default">
            {t('buildPlacement.defaultNode')}
          </Label>
          <NativeSelect
            id="placement-default"
            className="w-full"
            value={defaultNode}
            disabled={save.isPending}
            onChange={(e) => setDefaultNode(e.target.value)}
          >
            <option value="">{t('buildPlacement.defaultNone')}</option>
            {defaultMissing ? (
              <option value={defaultNode}>{defaultNode}</option>
            ) : null}
            {nodes.map((n) => (
              <option key={n.id} value={n.id}>
                {n.name}
              </option>
            ))}
          </NativeSelect>
          <p className="text-xs text-muted-foreground">
            {t('buildPlacement.defaultHelp')}
          </p>
        </div>
        <fieldset className="space-y-1.5" disabled={save.isPending}>
          <legend className="text-sm font-medium">
            {t('buildPlacement.policy')}
          </legend>
          {POLICIES.map((p) => (
            <label key={p} className="flex items-start gap-2 text-sm">
              <input
                type="radio"
                name="placement-policy"
                value={p}
                checked={policy === p}
                onChange={() => setPolicy(p)}
                className="mt-1 accent-(--glinr-accent-solid)"
              />
              <span>
                <span className="block font-medium">{policyText[p][0]}</span>
                <span className="block text-xs text-muted-foreground">
                  {policyText[p][1]}
                </span>
              </span>
            </label>
          ))}
        </fieldset>
      </div>

      {policy === 'never' ? (
        <Alert variant="warning">
          <TriangleAlertGlassIcon aria-hidden="true" />
          <AlertDescription>
            <span className="block">
              {noBuildNode
                ? t('buildPlacement.neverProblem')
                : t('buildPlacement.neverWarning')}
            </span>
            <span className="mt-1.5 flex flex-wrap items-center gap-2">
              {noBuildNode ? (
                <Button
                  type="button"
                  size="sm"
                  disabled={save.isPending}
                  onClick={() => {
                    setPolicy('last_resort')
                    submit('last_resort')
                  }}
                >
                  {t('buildPlacement.fixLastResort')}
                </Button>
              ) : null}
              <Link
                to="/nodes"
                search={{ builds: 1 }}
                className="text-sm underline underline-offset-2"
              >
                {t('buildPlacement.addNode')}
              </Link>
            </span>
          </AlertDescription>
        </Alert>
      ) : null}

      <div className="flex flex-wrap items-center justify-end gap-2">
        {dirty ? (
          <span className="mr-auto text-xs text-muted-foreground">
            {t('buildPlacement.unsaved')}
          </span>
        ) : null}
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={!dirty || save.isPending}
          onClick={reset}
        >
          {t('buildPlacement.reset')}
        </Button>
        <Button
          type="button"
          size="sm"
          disabled={!dirty || save.isPending}
          onClick={() => submit(policy)}
        >
          {save.isPending
            ? t('buildPlacement.saving')
            : t('buildPlacement.save')}
        </Button>
      </div>

      <details className="text-sm">
        <Summary className="text-muted-foreground">
          {t('buildPlacement.cliSummary')}
        </Summary>
        <p className="mt-1.5 text-xs text-muted-foreground">
          {t('buildPlacement.cliHelp')}
        </p>
        <code className="mt-1 block overflow-x-auto rounded-md bg-muted px-2 py-1 text-xs">
          {cliCommand}
        </code>
      </details>
    </div>
  )
}

// Root-only: where builds run first, the default node and the control plane policy.
export function BuildOrderCard() {
  const { t } = useTranslation('deploys')
  const { data, isPending, isError, refetch } = useBuildPlacement(true)
  // Keyed on saved values so a poll that only changes slots keeps the draft.
  const key = data
    ? JSON.stringify([
        data.order ?? [],
        data.default_node,
        data.control_plane_policy,
        (data.nodes ?? []).map((n) => n.id),
      ])
    : 'pending'
  return (
    <Card data-testid="build-order-card">
      <CardHeader>
        <CardTitle>{t('buildPlacement.title')}</CardTitle>
        <p className="text-sm text-muted-foreground">
          {t('buildPlacement.description')}
        </p>
      </CardHeader>
      <CardContent>
        {isPending ? (
          <Skeleton className="h-24 w-full" />
        ) : isError ? (
          <div className="flex flex-wrap items-center gap-3">
            <p role="alert" className="text-sm text-destructive">
              {t('buildPlacement.loadFailed')}
            </p>
            <Button variant="outline" size="sm" onClick={() => void refetch()}>
              {t('buildPlacement.retry')}
            </Button>
          </div>
        ) : (
          <PlacementForm key={key} data={data} />
        )}
      </CardContent>
    </Card>
  )
}
