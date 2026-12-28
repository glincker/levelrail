import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { InfoGlassIcon, LockGlassIcon } from '@thesvg/ui-react'
import type {
  EnvironmentCompare,
  EnvironmentEnvDiffStatus,
} from '../types/environmentCompare'
import { environmentCompareKeys } from '../queries/environmentCompare'
import {
  environmentEnvQueryKey,
  fetchEnvironmentEnv,
  setEnvironmentEnv,
} from '../queries/environmentEnv'
import {
  buildCompareRows,
  type CompareRow,
} from '../lib/environmentCompareRows'
import { PromoteAllDialog } from './PromoteAllDialog'
import { EnvironmentEnvCopyDialog } from './EnvironmentEnvCopyDialog'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Alert, AlertDescription } from '@/components/ui/alert'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'

const STATUS_VARIANT: Record<
  EnvironmentEnvDiffStatus,
  'success' | 'destructive' | 'warning' | 'outline'
> = {
  only_in_a: 'success',
  only_in_b: 'destructive',
  changed: 'warning',
  masked: 'outline',
}

type Side = 'a' | 'b'

// Side-by-side env vars of two environments. Secret values never leave the
// server, so secret rows show a lock and offer no copy.
export function EnvironmentEnvCompareView({
  compare,
  projectId,
}: {
  compare: EnvironmentCompare
  projectId: string
}) {
  const t = useUntypedNamespaceT('environments')
  const queryClient = useQueryClient()
  const [onlyDiff, setOnlyDiff] = useState(true)
  const [keyFilter, setKeyFilter] = useState('')
  const [pending, setPending] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [selected, setSelected] = useState<string[]>([])
  const [copyTo, setCopyTo] = useState<Side | null>(null)
  const nameA = compare.a.environment.name
  const nameB = compare.b.environment.name
  const rows = buildCompareRows(compare)
  const inScope = onlyDiff ? rows.filter((r) => r.status !== null) : rows
  const needle = keyFilter.trim().toLowerCase()
  const shown = inScope.filter((r) => r.key.toLowerCase().includes(needle))
  const selectedRows = rows.filter((r) => selected.includes(r.key))
  // A key can only be copied from the side that has it.
  const keysFor = (to: Side) =>
    selectedRows.filter((r) => (to === 'b' ? r.a : r.b)).map((r) => r.key)
  const copyKeys = copyTo === null ? [] : keysFor(copyTo)

  async function copy(row: CompareRow, to: Side) {
    const value = to === 'b' ? row.a?.value : row.b?.value
    const target = to === 'b' ? compare.b.environment : compare.a.environment
    if (value === undefined) return
    setBusy(true)
    try {
      // The PUT replaces the whole set; placeholders keep their stored value.
      const current = await fetchEnvironmentEnv(target.id)
      const updated = await setEnvironmentEnv(target.id, {
        ...current,
        [row.key]: value,
      })
      queryClient.setQueryData(environmentEnvQueryKey(target.id), updated)
      await queryClient.invalidateQueries({
        queryKey: environmentCompareKeys.compare(
          projectId,
          compare.a.environment.id,
          compare.b.environment.id,
        ),
      })
      toast.add({
        title: t('compare.copied', { key: row.key, name: target.name }),
        type: 'success',
      })
    } catch (err) {
      toast.add({
        title: t('compare.copyFailed', { key: row.key }),
        description: err instanceof Error ? err.message : undefined,
        type: 'error',
      })
    } finally {
      setBusy(false)
      setPending(null)
    }
  }

  function copyButton(row: CompareRow, to: Side) {
    if (!(to === 'b' ? row.canCopyToB : row.canCopyToA)) return null
    const name = to === 'b' ? nameB : nameA
    const id = `${to}:${row.key}`
    const confirming = pending === id
    return (
      <Button
        type="button"
        size="sm"
        variant={confirming ? 'default' : 'outline'}
        disabled={busy}
        aria-label={t(confirming ? 'compare.confirmAria' : 'compare.copyAria', {
          key: row.key,
          name,
        })}
        onClick={() => {
          if (confirming) void copy(row, to)
          else setPending(id)
        }}
        onBlur={() => {
          setPending((p) => (p === id ? null : p))
        }}
      >
        {confirming ? t('compare.confirm') : t('compare.copyTo', { name })}
      </Button>
    )
  }

  function cell(row: CompareRow, side: Side) {
    const entry = row[side]
    const differs = row.status !== null && row.status !== 'masked'
    return (
      <TableCell
        className={cn(
          'max-w-64 whitespace-normal break-all font-mono text-xs',
          differs && 'bg-warning/10',
        )}
      >
        {entry === undefined ? (
          <span className="text-muted-foreground">{t('compare.missing')}</span>
        ) : entry.secret ? (
          <span className="inline-flex items-center gap-1 text-muted-foreground">
            <LockGlassIcon className="size-4" aria-hidden="true" />
            {t('compare.secretHidden')}
          </span>
        ) : (
          entry.value || (
            <span className="text-muted-foreground">{t('compare.empty')}</span>
          )
        )}
      </TableCell>
    )
  }

  return (
    <div className="space-y-4">
      <Card>
        <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-3 space-y-0">
          <CardTitle>{t('compare.drift')}</CardTitle>
          <div className="flex flex-wrap items-center gap-3">
            <Input
              type="search"
              className="h-8 w-48"
              aria-label={t('compare.filterKeys')}
              placeholder={t('compare.filterKeys')}
              value={keyFilter}
              onChange={(e) => {
                setKeyFilter(e.target.value)
              }}
            />
            <div className="flex items-center gap-2">
              <Checkbox
                id="compare-only-diff"
                checked={onlyDiff}
                onCheckedChange={(v) => {
                  setOnlyDiff(v === true)
                }}
              />
              <Label htmlFor="compare-only-diff" className="text-sm">
                {t('compare.onlyDiff')}
              </Label>
            </div>
            {(['b', 'a'] as const).map((to) => {
              const count = keysFor(to).length
              if (count === 0) return null
              return (
                <Button
                  key={to}
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    setCopyTo(to)
                  }}
                >
                  {t('compare.copySelected', {
                    count,
                    name: to === 'b' ? nameB : nameA,
                  })}
                </Button>
              )
            })}
            <PromoteAllDialog
              projectId={projectId}
              from={compare.a.environment.id}
              to={compare.b.environment.id}
              fromName={nameA}
              toName={nameB}
            />
          </div>
        </CardHeader>
        <CardContent>
          {shown.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              {inScope.length > 0
                ? t('compare.noMatch')
                : t('compare.noDiff', { a: nameA, b: nameB })}
            </p>
          ) : (
            <div className="overflow-x-auto">
              <Table aria-label={t('compare.tableLabel')}>
                <TableHeader>
                  <TableRow>
                    <TableHead className="w-8" />
                    <TableHead>{t('compare.key')}</TableHead>
                    <TableHead>{nameA}</TableHead>
                    <TableHead>{nameB}</TableHead>
                    <TableHead>
                      <span className="sr-only">{t('compare.actions')}</span>
                    </TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {shown.map((row) => (
                    <TableRow key={row.key}>
                      <TableCell>
                        {row.status ? (
                          <Checkbox
                            aria-label={t('compare.selectRow', {
                              key: row.key,
                            })}
                            checked={selected.includes(row.key)}
                            onCheckedChange={(v) => {
                              setSelected((cur) =>
                                v === true
                                  ? [...cur, row.key]
                                  : cur.filter((k) => k !== row.key),
                              )
                            }}
                          />
                        ) : null}
                      </TableCell>
                      <TableCell className="whitespace-normal font-mono text-xs font-medium">
                        <span className="flex flex-wrap items-center gap-2">
                          <span className="break-all">{row.key}</span>
                          {row.status ? (
                            <Badge variant={STATUS_VARIANT[row.status]}>
                              {t(`compare.status.${row.status}`, {
                                a: nameA,
                                b: nameB,
                              })}
                            </Badge>
                          ) : null}
                        </span>
                      </TableCell>
                      {cell(row, 'a')}
                      {cell(row, 'b')}
                      <TableCell>
                        <span className="flex justify-end gap-2">
                          {copyButton(row, 'b')}
                          {copyButton(row, 'a')}
                        </span>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </CardContent>
      </Card>

      {copyTo !== null ? (
        <EnvironmentEnvCopyDialog
          open
          onOpenChange={(next) => {
            if (!next) {
              setCopyTo(null)
              setSelected([])
            }
          }}
          projectId={projectId}
          compareA={compare.a.environment.id}
          compareB={compare.b.environment.id}
          from={
            copyTo === 'a' ? compare.b.environment.id : compare.a.environment.id
          }
          to={
            copyTo === 'a' ? compare.a.environment.id : compare.b.environment.id
          }
          fromName={copyTo === 'a' ? nameB : nameA}
          toName={copyTo === 'a' ? nameA : nameB}
          keys={copyKeys}
        />
      ) : null}

      <Alert>
        <InfoGlassIcon className="size-5 text-tone-info" />
        <AlertDescription>{compare.note}</AlertDescription>
      </Alert>
    </div>
  )
}
