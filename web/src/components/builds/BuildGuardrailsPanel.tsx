import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { Badge } from '@/components/ui/badge'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '../../hooks/useIsRoot'
import { ApiErrorAlert } from '../ApiErrorAlert'
import {
  useBuildGuardrails,
  useSetBuildLimits,
  type BuildGuardrailNode,
  type BuildLimitField,
  type BuildLimitsRequest,
} from '../../queries/buildPerformance'
import {
  LIMIT_FIELDS,
  changesToRequest,
  guardrailChanges,
  type GuardrailChange,
} from './buildGuardrailFix'

const LEVEL_BADGE = {
  safe: 'success',
  custom: 'info',
  danger: 'destructive',
} as const

type T = TFunction<'buildPerformance'>

function amount(t: T, field: BuildLimitField, value: number): string {
  switch (field) {
    case 'memory_mb':
      return t('guardrails.value.memory', { value })
    case 'cpu_millis':
      return t('guardrails.value.cores', { value: value / 1000 })
    case 'timeout_seconds':
      return t('guardrails.value.minutes', {
        value: Math.round((value / 60) * 100) / 100,
      })
    default:
      return String(value)
  }
}

function limitText(t: T, field: BuildLimitField, value: number): string {
  return value > 0 ? amount(t, field, value) : t('guardrails.value.none')
}

function safeText(t: T, field: BuildLimitField, n: BuildGuardrailNode): string {
  if (!n.known) return t('guardrails.value.unknown')
  if (n.envelope.exhausted) return t('guardrails.value.noRoom')
  const value = n.envelope[field]
  return value > 0 ? amount(t, field, value) : t('guardrails.value.unknown')
}

function ceilingText(
  t: T,
  field: BuildLimitField,
  n: BuildGuardrailNode,
): string {
  const values: Record<BuildLimitField, number> = {
    max_concurrent: n.ceilings.max_concurrent,
    memory_mb: n.ceilings.memory_total_mb,
    cpu_millis: n.capacity.cpus * 1000,
    timeout_seconds: n.ceilings.timeout_seconds,
  }
  const value = values[field]
  // Unlike the limits, 0 here means the size is not known.
  if (value <= 0) return t('guardrails.value.unknown')
  return field === 'memory_mb'
    ? t('guardrails.value.memoryTotal', { value })
    : amount(t, field, value)
}

function ServerLimits({ node }: { node: BuildGuardrailNode }) {
  const { t } = useTranslation('buildPerformance')
  const findings = node.findings ?? []
  return (
    <section aria-label={node.name} className="space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="min-w-0 text-sm font-medium break-words">{node.name}</h3>
        <Badge variant={LEVEL_BADGE[node.level]}>
          {t(`guardrails.level.${node.level}`)}
        </Badge>
        <span className="text-sm text-muted-foreground">
          {node.known
            ? t('guardrails.freeMemory', { value: node.capacity.pool_mb })
            : t('guardrails.unknownSize')}
        </span>
      </div>
      {node.known && node.envelope.exhausted ? (
        <Banner
          variant="warning"
          title={t('guardrails.exhausted')}
          action={
            <Button size="sm" variant="outline" render={<Link to="/nodes" />}>
              {t('guardrails.exhaustedLink')}
            </Button>
          }
        />
      ) : null}
      {node.enforcement === 'not_enforced' ? (
        <Banner variant="warning" title={t('guardrails.notEnforced')} />
      ) : null}
      {node.enforcement === 'unknown' ? (
        <p className="text-sm text-muted-foreground">
          {t('guardrails.capsUnknown')}
        </p>
      ) : null}
      <Table density="compact">
        <TableHeader>
          <TableRow>
            <TableHead>{t('guardrails.col.limit')}</TableHead>
            <TableHead>{t('guardrails.col.effective')}</TableHead>
            <TableHead>{t('guardrails.col.safe')}</TableHead>
            <TableHead>{t('guardrails.col.ceiling')}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {LIMIT_FIELDS.map((field) => (
            <TableRow key={field}>
              <TableCell>{t(`guardrails.field.${field}`)}</TableCell>
              <TableCell className="tabular-nums">
                {limitText(t, field, node.effective[field])}
              </TableCell>
              <TableCell className="tabular-nums">
                {safeText(t, field, node)}
              </TableCell>
              <TableCell className="tabular-nums">
                {ceilingText(t, field, node)}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {findings.length > 0 ? (
        <ul className="space-y-1 text-sm">
          {findings.map((f) => (
            <li key={f.field} className="flex flex-wrap items-center gap-2">
              <Badge variant={LEVEL_BADGE[f.level]}>
                {t(`guardrails.field.${f.field}`)}
              </Badge>
              <span className="min-w-0 break-words text-muted-foreground">
                {f.message}
              </span>
            </li>
          ))}
        </ul>
      ) : null}
    </section>
  )
}

function FixDialog({
  changes,
  nodes,
  overrides,
  onClose,
  onFixed,
}: {
  changes: GuardrailChange[]
  nodes: BuildGuardrailNode[]
  overrides: BuildLimitsRequest
  onClose: () => void
  onFixed: () => void
}) {
  const { t } = useTranslation('buildPerformance')
  const save = useSetBuildLimits()
  const names = (list: BuildGuardrailNode[]) =>
    list.map((n) => n.name).join(', ')
  const unknown = nodes.filter((n) => !n.known)
  const exhausted = nodes.filter((n) => n.known && n.envelope.exhausted)
  const uncapped = nodes.filter((n) => n.enforcement === 'not_enforced')
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open && !save.isPending) onClose()
      }}
      size="md"
      title={t('guardrails.dialog.title')}
      subtitle={t('guardrails.dialog.description')}
    >
      <div className="space-y-3">
        <Table density="compact">
          <TableHeader>
            <TableRow>
              <TableHead>{t('guardrails.col.limit')}</TableHead>
              <TableHead>{t('guardrails.col.current')}</TableHead>
              <TableHead>{t('guardrails.col.next')}</TableHead>
              <TableHead>{t('guardrails.col.server')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {changes.map((c) => (
              <TableRow key={c.field}>
                <TableCell>{t(`guardrails.field.${c.field}`)}</TableCell>
                <TableCell className="tabular-nums">
                  {limitText(t, c.field, c.from)}
                  {overrides[c.field] !== undefined ? (
                    <Badge variant="outline" className="ml-2">
                      {t('settings.overridden')}
                    </Badge>
                  ) : null}
                </TableCell>
                <TableCell className="font-medium tabular-nums">
                  {limitText(t, c.field, c.to)}
                </TableCell>
                <TableCell>{c.server}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
        {uncapped.length > 0 ? (
          <Banner
            variant="warning"
            title={t('guardrails.dialog.notEnforced', {
              servers: names(uncapped),
            })}
          />
        ) : null}
        <ul className="list-disc space-y-1 ps-5 text-sm text-muted-foreground">
          <li>{t('guardrails.dialog.appsNote')}</li>
          {unknown.length > 0 ? (
            <li>
              {t('guardrails.dialog.skippedUnknown', {
                servers: names(unknown),
              })}
            </li>
          ) : null}
          {exhausted.length > 0 ? (
            <li>
              {t('guardrails.dialog.skippedExhausted', {
                servers: names(exhausted),
              })}
            </li>
          ) : null}
        </ul>
        {save.isError ? <ApiErrorAlert error={save.error} /> : null}
      </div>
      <ModalFooter>
        <Button
          type="button"
          variant="outline"
          disabled={save.isPending}
          onClick={onClose}
        >
          {t('guardrails.dialog.cancel')}
        </Button>
        <Button
          type="button"
          writeAction
          disabled={save.isPending}
          onClick={() => {
            save.mutate(changesToRequest(changes), {
              onSuccess: () => {
                toast.add({ title: t('settings.saved'), type: 'success' })
                onFixed()
                onClose()
              },
            })
          }}
        >
          {save.isPending
            ? t('guardrails.dialog.saving')
            : t('guardrails.dialog.save')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}

/** Compares the global build limits with what each build server can take. */
export function BuildGuardrailsPanel({
  overrides,
  onFixed,
}: {
  overrides: BuildLimitsRequest
  onFixed: () => void
}) {
  const { t } = useTranslation('buildPerformance')
  const isRoot = useIsRoot()
  const { data, isPending, isError, isFetching, refetch } = useBuildGuardrails()
  // Holds what was previewed, so a refetch cannot swap the values under the button.
  const [preview, setPreview] = useState<GuardrailChange[] | null>(null)

  if (isPending) return <Skeleton className="h-48 w-full" />
  const nodes = data?.nodes ?? []
  const changes = guardrailChanges(nodes)
  return (
    <Card>
      <CardContent className="space-y-5">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0 space-y-1">
            <h2 className="text-base font-medium">{t('guardrails.title')}</h2>
            <p className="text-sm text-muted-foreground">
              {t('guardrails.description')}
            </p>
          </div>
          {isRoot && !isError && changes.length > 0 ? (
            <Button
              type="button"
              onClick={() => {
                setPreview(changes)
              }}
            >
              {t('guardrails.fix')}
            </Button>
          ) : null}
        </div>
        {isError ? (
          <Banner
            variant="critical"
            title={t('guardrails.loadError')}
            action={
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={isFetching}
                onClick={() => {
                  void refetch()
                }}
              >
                {t('guardrails.retry')}
              </Button>
            }
          />
        ) : nodes.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {t('guardrails.empty')}
          </p>
        ) : (
          nodes.map((n) => <ServerLimits key={n.id || n.name} node={n} />)
        )}
        {preview ? (
          <FixDialog
            changes={preview}
            nodes={nodes}
            overrides={overrides}
            onClose={() => {
              setPreview(null)
            }}
            onFixed={onFixed}
          />
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: d796ef251304
