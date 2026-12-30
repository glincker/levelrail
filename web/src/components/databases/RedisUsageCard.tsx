import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { formatSize } from '../../lib/format'
import {
  databaseParamsQuery,
  useDatabaseParamsAction,
} from '../../queries/databaseParams'
import {
  useRedisUsage,
  type RedisUsage,
  type RedisUsageKey,
} from '../../queries/redisUsage'

function KeyList({
  title,
  keys,
}: Readonly<{ title: string; keys: RedisUsageKey[] }>) {
  if (keys.length === 0) return null
  return (
    <div className="space-y-1">
      <h3 className="text-xs font-semibold text-muted-foreground">{title}</h3>
      <ul className="divide-y divide-border">
        {keys.map((k) => (
          <li key={k.key} className="flex items-baseline gap-3 py-1 text-xs">
            <span className="min-w-0 flex-1 font-mono break-all">{k.key}</span>
            <span className="text-muted-foreground">{k.type}</span>
            <span className="tabular-nums">{formatSize(k.bytes)}</span>
          </li>
        ))}
      </ul>
    </div>
  )
}

function Fix({
  database,
  policy,
  reason,
  onApplied,
}: Readonly<{
  database: string
  policy: string
  reason: string
  onApplied: () => void
}>) {
  const { t } = useTranslation('databases')
  const params = useQuery(databaseParamsQuery(database))
  const action = useDatabaseParamsAction(database)
  const [open, setOpen] = useState(false)

  if (!params.data?.supported) return null
  // Apply restarts with everything staged, so an earlier change is left to the panel.
  if (params.data.has_pending && !action.isPending)
    return (
      <p className="text-sm">
        {t('redisUsage.staged')}{' '}
        <a href="#parameters" className="underline underline-offset-4">
          {t('params.title')}
        </a>
      </p>
    )

  async function apply() {
    try {
      await action.mutateAsync({
        kind: 'stage',
        change: { set: { 'maxmemory-policy': policy } },
      })
      await action.mutateAsync({ kind: 'apply' })
      setOpen(false)
      onApplied()
    } catch (error) {
      setOpen(false)
      toast.add({
        title: t('params.failed'),
        description: error instanceof Error ? error.message : undefined,
        type: 'error',
      })
    }
  }

  return (
    <>
      <Button type="button" size="sm" onClick={() => setOpen(true)}>
        {t('redisUsage.fix', { policy })}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="sm"
        title={t('redisUsage.confirmTitle', { policy })}
        subtitle={t('redisUsage.confirmRestart', { name: database })}
      >
        <p className="text-sm wrap-anywhere">{reason}</p>
        <ModalFooter>
          <Button type="button" variant="ghost" onClick={() => setOpen(false)}>
            {t('redisUsage.cancel')}
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={action.isPending}
            onClick={() => void apply()}
          >
            {t('params.apply')}
          </Button>
        </ModalFooter>
      </ModalShell>
    </>
  )
}

function Report({
  database,
  report,
  onApplied,
}: Readonly<{
  database: string
  report: RedisUsage
  onApplied: () => void
}>) {
  const { t } = useTranslation('databases')
  const { sample, memory, advice, no_expiry: noExpiry } = report
  const scanned = sample.keys_scanned
  let coverage = t('redisUsage.complete', { scanned })
  if (!sample.complete)
    coverage =
      sample.keys_total < 0
        ? t('redisUsage.sampleUnknownTotal', { scanned })
        : t('redisUsage.sample', { scanned, total: sample.keys_total })
  return (
    <div className="space-y-3 text-sm">
      <p className="font-medium">
        {coverage}{' '}
        {t('redisUsage.measured', { size: formatSize(sample.measured_bytes) })}
      </p>
      <p className="text-muted-foreground">{t('redisUsage.dbZero')}</p>
      <p>
        {t('redisUsage.memory', {
          used: formatSize(memory.used_bytes),
          max:
            memory.max_bytes > 0
              ? formatSize(memory.max_bytes)
              : t('redisUsage.noLimit'),
          policy: memory.policy || t('redisUsage.unknown'),
        })}
      </p>
      {report.prefixes.length > 0 ? (
        <div className="overflow-x-auto">
          <table
            aria-label={t('redisUsage.prefixes')}
            className="w-full text-xs"
          >
            <thead className="text-left text-muted-foreground">
              <tr>
                <th scope="col" className="py-1 pr-3 font-medium">
                  {t('redisUsage.prefix')}
                </th>
                <th scope="col" className="py-1 pr-3 font-medium">
                  {t('redisUsage.keys')}
                </th>
                <th scope="col" className="py-1 pr-3 font-medium">
                  {t('redisUsage.size')}
                </th>
                <th scope="col" className="py-1 font-medium">
                  {t('redisUsage.noExpiryColumn')}
                </th>
              </tr>
            </thead>
            <tbody className="tabular-nums">
              {report.prefixes.map((p) => (
                <tr key={p.prefix} className="border-t border-border">
                  <td className="py-1 pr-3 font-mono break-all">{p.prefix}</td>
                  <td className="py-1 pr-3">{p.keys}</td>
                  <td className="py-1 pr-3">{formatSize(p.bytes)}</td>
                  <td className="py-1">{p.no_expiry}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : null}
      {report.other_prefixes > 0 ? (
        <p className="text-xs text-muted-foreground">
          {t('redisUsage.others', {
            prefixes: report.other_prefixes,
            keys: report.other_keys,
            size: formatSize(report.other_bytes),
          })}
        </p>
      ) : null}
      <KeyList title={t('redisUsage.biggest')} keys={report.biggest} />
      <p>
        {t('redisUsage.noExpiry', {
          keys: noExpiry.keys,
          size: formatSize(noExpiry.bytes),
        })}
      </p>
      <KeyList
        title={t('redisUsage.noExpiryLargest')}
        keys={noExpiry.largest}
      />
      <p className="wrap-anywhere">{advice.reason}</p>
      {advice.suggested_policy && report.can_fix ? (
        <Fix
          database={database}
          policy={advice.suggested_policy}
          reason={advice.reason}
          onApplied={onApplied}
        />
      ) : null}
      {advice.suggested_policy && !report.can_fix ? (
        <p className="text-muted-foreground">
          {t('redisUsage.suggested', { policy: advice.suggested_policy })}
        </p>
      ) : null}
    </div>
  )
}

export function RedisUsageCard({ database }: Readonly<{ database: string }>) {
  const { t } = useTranslation('databases')
  const usage = useRedisUsage(database)
  return (
    <Card>
      <CardHeader className="flex flex-row items-center justify-between gap-3">
        <CardTitle>{t('redisUsage.title')}</CardTitle>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={usage.isFetching}
          onClick={() => void usage.refetch()}
        >
          {usage.isFetching ? t('redisUsage.running') : t('redisUsage.run')}
        </Button>
      </CardHeader>
      <CardContent className="space-y-3">
        {usage.isError ? (
          <p role="alert" className="text-sm wrap-anywhere text-destructive">
            {usage.error.message}
          </p>
        ) : null}
        {usage.data ? (
          <Report
            database={database}
            report={usage.data}
            onApplied={() => void usage.refetch()}
          />
        ) : (
          <p className="text-sm text-muted-foreground">
            {t('redisUsage.intro')}
          </p>
        )}
      </CardContent>
    </Card>
  )
}

// ref: 828d32fa8125
