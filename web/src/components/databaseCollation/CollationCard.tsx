import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Progress } from '@/components/ui/progress'
import { Skeleton } from '@/components/ui/skeleton'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ApiError } from '../../lib/apiError'
import { formatBytes } from '../../lib/format'
import {
  useCollationCheck,
  useCollationRun,
  useStopCollationRebuild,
  type CollationCheck,
  type CollationRun,
} from '../../queries/databaseCollation'
import { CollationRebuildDialog } from './CollationRebuildDialog'

const STATE_BADGE = {
  ok: 'success',
  changed: 'warning',
  unknown: 'muted',
  unreadable: 'muted',
} as const

function RunStatus({
  database,
  run,
  mayAct,
}: Readonly<{ database: string; run: CollationRun; mayAct: boolean }>) {
  const { t } = useTranslation('databaseCollation')
  const stop = useStopCollationRebuild(database)
  const running = run.status === 'running'
  return (
    <div className="grid gap-2 rounded-md border p-3 text-sm">
      <div className="flex flex-wrap items-center gap-3">
        <p role="status" className="flex-1 font-medium">
          {t(`run.${run.status}`, { done: run.done, total: run.total })}
        </p>
        {running && mayAct ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={run.stopping || stop.isPending}
            onClick={() => {
              stop.mutate(run.id)
            }}
          >
            {run.stopping ? t('stopping') : t('stop')}
          </Button>
        ) : null}
      </div>
      {running ? (
        <>
          <Progress
            value={run.total > 0 ? (run.done / run.total) * 100 : null}
            aria-label={t('progress')}
          />
          {run.current ? (
            <TruncatedText
              as="p"
              text={t('current', { index: run.current })}
              className="truncate text-xs text-muted-foreground"
            />
          ) : null}
          <p className="text-xs text-muted-foreground">{t('mayLeave')}</p>
        </>
      ) : null}
      {run.error ? (
        <p role="alert" className="text-destructive">
          {run.error}
        </p>
      ) : null}
      {stop.isError ? (
        <p role="alert" className="text-destructive">
          {stop.error.message}
        </p>
      ) : null}
      {run.problems?.length ? (
        <ul className="grid list-disc gap-1 ps-5">
          {run.problems.map((p) => (
            <li
              key={`${p.kind}:${p.database}:${p.message}`}
              className="break-words"
            >
              {p.message}
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  )
}

function Verdict({ check }: Readonly<{ check: CollationCheck }>) {
  const { t } = useTranslation('databaseCollation')
  const act = check.state === 'changed' || check.state === 'unknown'
  return (
    <div className="grid gap-1 text-sm">
      <p>{t(`state.${check.state}`, { database: check.database })}</p>
      {act && check.indexes > 0 ? (
        <p className="text-muted-foreground">
          {t('amount', {
            n: check.indexes,
            size: formatBytes(check.bytes),
          })}
        </p>
      ) : null}
      {check.unusable?.length ? (
        <div className="grid gap-1">
          <p className="font-medium">{t('unusable')}</p>
          <ul className="grid list-disc gap-1 ps-5 font-mono text-xs">
            {check.unusable.map((i) => (
              <li
                key={`${i.database}/${i.schema}.${i.index}`}
                className="break-all"
              >
                {i.database}: {i.schema}.{i.index}
              </li>
            ))}
          </ul>
        </div>
      ) : null}
    </div>
  )
}

// Says whether a Postgres server's text indexes still match its image, and rebuilds them online.
export default function CollationCard({
  database,
}: Readonly<{ database: string }>) {
  const { t } = useTranslation('databaseCollation')
  const check = useCollationCheck(database)
  const run = useCollationRun(database)
  const [open, setOpen] = useState(false)
  const running = run.data?.status === 'running'

  // Without the right to read the data there is nothing to show here.
  if (check.error instanceof ApiError && check.error.status === 403) return null

  return (
    <Card>
      <CardHeader className="flex flex-row flex-wrap items-center gap-3">
        <CardTitle>{t('title')}</CardTitle>
        {check.data ? (
          <Badge variant={STATE_BADGE[check.data.state]}>
            {t(`badge.${check.data.state}`)}
          </Badge>
        ) : null}
        <Button
          type="button"
          size="sm"
          variant="ghost"
          className="ms-auto"
          disabled={check.isFetching}
          onClick={() => {
            void check.refetch()
          }}
        >
          {check.isFetching ? t('checking') : t('checkAgain')}
        </Button>
      </CardHeader>
      <CardContent className="space-y-3">
        {check.isPending ? <Skeleton className="h-12 w-full" /> : null}
        {check.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {check.error.message}
          </p>
        ) : null}
        {check.data ? <Verdict check={check.data} /> : null}
        {run.data ? (
          <RunStatus
            database={database}
            run={run.data}
            mayAct={check.data?.may_act ?? false}
          />
        ) : null}
        {check.data && !running ? (
          <div className="grid justify-items-start gap-1">
            {check.data.can_rebuild && check.data.may_act ? (
              <Button
                type="button"
                size="sm"
                onClick={() => {
                  setOpen(true)
                }}
              >
                {t('rebuild')}
              </Button>
            ) : null}
            {check.data.can_rebuild && !check.data.may_act ? (
              <p className="text-sm text-muted-foreground">{t('needsRoot')}</p>
            ) : null}
            {check.data.refused &&
            check.data.refused_code !== 'nothing_to_do' ? (
              <p className="text-sm text-muted-foreground">
                {check.data.refused}
              </p>
            ) : null}
          </div>
        ) : null}
      </CardContent>
      {open && check.data ? (
        <CollationRebuildDialog
          check={check.data}
          reload={() => check.refetch()}
          onClose={() => {
            setOpen(false)
          }}
        />
      ) : null}
    </Card>
  )
}

// ref: 607a922f9d6f
