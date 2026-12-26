import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { ChevronDownGlassIcon, RotateCcwGlassIcon } from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { formatAbsoluteTime, formatRelativeTime } from '../../lib/relativeTime'
import { useEnvironments } from '../../queries/environments'
import {
  useEnvironmentPromotions,
  type EnvironmentPromotion,
} from '../../queries/environmentPromotions'
import { UndoPromotionDialog } from './UndoPromotionDialog'
import { shortDigest } from './promotionDigest'

type ChipVariant = 'success' | 'warning' | 'destructive' | 'info'

const RESULT_VARIANT: Record<string, ChipVariant> = {
  promoted: 'success',
  restored: 'info',
  pending_approval: 'warning',
  failed: 'destructive',
  blocked: 'destructive',
}

// The first app that did not simply promote decides the chip.
function rowResult(p: EnvironmentPromotion): string {
  return p.apps.find((a) => a.result !== 'promoted')?.result ?? 'promoted'
}

function canUndo(p: EnvironmentPromotion): boolean {
  return (
    !p.undone_by &&
    !p.undo_of &&
    // Blocked and failed apps did not move, so the undo plan skips them.
    p.apps.some((a) => a.result === 'promoted')
  )
}

function PromotionRow({
  p,
  fromName,
  undoOfAt,
  onUndo,
}: Readonly<{
  p: EnvironmentPromotion
  fromName: string
  undoOfAt?: string
  onUndo: () => void
}>) {
  const t = useUntypedNamespaceT('environments')
  const [open, setOpen] = useState(false)
  const result = rowResult(p)
  const undone = Boolean(p.undone_by)
  return (
    <li className={undone ? 'py-2 text-muted-foreground' : 'py-2'}>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
        <time dateTime={p.at} title={formatAbsoluteTime(p.at)} className="w-24">
          {formatRelativeTime(p.at)}
        </time>
        <span>
          {p.undo_of
            ? undoOfAt
              ? t('promotions.undo_of', { time: formatRelativeTime(undoOfAt) })
              : t('promotions.undo_of_earlier')
            : t('promotions.from', { env: fromName })}
        </span>
        <button
          type="button"
          aria-expanded={open}
          onClick={() => {
            setOpen((v) => !v)
          }}
          className="inline-flex items-center gap-1 rounded text-xs underline-offset-2 hover:underline focus-visible:ring-2 focus-visible:ring-ring"
        >
          <ChevronDownGlassIcon
            className={open ? 'size-3.5' : 'size-3.5 -rotate-90'}
            aria-hidden
          />
          {t('promotions.apps', { count: p.apps.length })}
        </button>
        <span className="text-xs text-muted-foreground">{p.by}</span>
        {undone ? (
          <Badge variant="muted">
            {t('promotions.undone', { by: p.undone_by })}
          </Badge>
        ) : (
          <Badge variant={RESULT_VARIANT[result] ?? 'muted'}>
            {t(`promotions.result.${result}`, { defaultValue: result })}
          </Badge>
        )}
        {canUndo(p) ? (
          <Button
            size="sm"
            variant="outline"
            className="ml-auto"
            onClick={onUndo}
          >
            <RotateCcwGlassIcon className="size-4" data-icon="inline-start" />
            {t('promotions.undo.button')}
          </Button>
        ) : null}
      </div>
      {open ? (
        <ul className="mt-1 space-y-0.5 pl-6 font-mono text-xs text-muted-foreground">
          {p.apps.map((a) => (
            <li key={a.app}>
              {a.app}: {shortDigest(a.from_digest, a.from_image)}
              {' > '}
              {shortDigest(a.to_digest, a.to_image)}
              {a.reason ? (
                <span className="block font-sans text-destructive">
                  {t(`promotions.result.${a.result}`, {
                    defaultValue: a.result,
                  })}
                  : {a.reason}
                </span>
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}
    </li>
  )
}

export function PromotionHistoryCard({
  projectId,
  envId,
}: Readonly<{ projectId: string; envId: string }>) {
  const t = useUntypedNamespaceT('environments')
  const { data: environments } = useEnvironments(projectId)
  const q = useEnvironmentPromotions(envId)
  const [target, setTarget] = useState<EnvironmentPromotion | null>(null)
  const items = q.data?.pages.flatMap((pg) => pg.items) ?? []
  const envName = (id?: string) =>
    environments.find((e) => e.id === id)?.name ?? id ?? '-'
  const source = environments.find((e) => e.id !== envId)

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('promotions.title')}</CardTitle>
      </CardHeader>
      <CardContent>
        {q.isPending ? (
          <Skeleton className="h-8 w-full" />
        ) : q.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {q.error.message}
          </p>
        ) : items.length === 0 ? (
          <div className="flex flex-wrap items-center gap-3 text-sm text-muted-foreground">
            <span>{t('promotions.empty')}</span>
            {source ? (
              <Link
                to="/projects/$id/environments/compare"
                params={{ id: projectId }}
                search={{ a: source.id, b: envId }}
                className={buttonVariants({ variant: 'outline', size: 'sm' })}
              >
                {t('promotions.emptyAction', { env: source.name })}
              </Link>
            ) : null}
          </div>
        ) : (
          <ul className="divide-y divide-border">
            {items.map((p) => (
              <PromotionRow
                key={p.id}
                p={p}
                fromName={envName(p.from_env)}
                undoOfAt={items.find((o) => o.id === p.undo_of)?.at}
                onUndo={() => {
                  setTarget(p)
                }}
              />
            ))}
          </ul>
        )}
        {q.hasNextPage ? (
          <Button
            size="sm"
            variant="outline"
            className="mt-2"
            disabled={q.isFetchingNextPage}
            onClick={() => {
              void q.fetchNextPage()
            }}
          >
            {t('promotions.more')}
          </Button>
        ) : null}
        {target ? (
          <UndoPromotionDialog
            envId={envId}
            promotion={target}
            onClose={() => {
              setTarget(null)
            }}
          />
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: d7364d1fad7e
