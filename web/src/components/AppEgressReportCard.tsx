import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { useCanWriteSensitive } from '../hooks/useCanWriteSensitive'
import { parseEgressPorts } from '../lib/egressRules'
import { formatDate } from '../lib/format'
import { useAddEgressAllowRule } from '../queries/appEgress'
import {
  useAppEgressReport,
  type EgressReport,
} from '../queries/appEgressReport'

const DEFAULT_PORTS = '443'

type EmptyReason = 'off' | 'countersOnly' | 'noPolicy' | 'noNames'

function emptyReason(report: EgressReport): EmptyReason | null {
  if (!report.enabled) return 'off'
  if (report.privacy === 'counters_only') return 'countersOnly'
  if (!report.mode) return 'noPolicy'
  return report.names.length === 0 ? 'noNames' : null
}

// Read only dry run of the allowlist: which looked up names it would refuse.
export function AppEgressReportCard({ appName }: { appName: string }) {
  const { t } = useTranslation('network')
  const query = useAppEgressReport(appName)
  const add = useAddEgressAllowRule(appName)
  const canWrite = useCanWriteSensitive()
  const [ports, setPorts] = useState(DEFAULT_PORTS)

  const report = query.data
  const reason = report ? emptyReason(report) : null
  const parsed = parseEgressPorts(ports)
  const canAllow = report?.names.some((n) => n.would_deny) === true && canWrite

  function allow(host: string) {
    if (!parsed) return
    add.mutate(
      { host, ...parsed },
      {
        onSuccess: () =>
          toast.add({
            title: t('egress.report.added', { host, ports: ports.trim() }),
            type: 'success',
          }),
      },
    )
  }

  return (
    <Card>
      <CardHeader className="flex flex-wrap items-center justify-between gap-3">
        <div className="space-y-1">
          <CardTitle className="flex items-center gap-2">
            {t('egress.report.title')}
            <Badge variant="muted">{t('egress.report.beta')}</Badge>
          </CardTitle>
          {report && !reason ? (
            <CardDescription>
              {report.retention_hours > 0 && report.window_start
                ? t('egress.report.windowSaved', {
                    date: formatDate(report.window_start, report.window_start),
                    hours: report.retention_hours,
                  })
                : t('egress.report.windowMemory')}{' '}
              {t('egress.report.namesOnly')}
            </CardDescription>
          ) : null}
        </div>
        {canAllow ? (
          <div className="flex items-center gap-2">
            <Label htmlFor={`${appName}-egress-allow-ports`}>
              {t('egress.report.portsLabel')}
            </Label>
            <Input
              id={`${appName}-egress-allow-ports`}
              className="w-32 font-mono"
              inputMode="numeric"
              aria-invalid={!parsed}
              value={ports}
              onChange={(e) => {
                setPorts(e.target.value)
              }}
            />
          </div>
        ) : null}
      </CardHeader>
      <CardContent className="space-y-3">
        {query.isLoading ? <Skeleton className="h-12 w-full" /> : null}
        {query.error ? (
          <Alert variant="destructive">
            <AlertDescription>{query.error.message}</AlertDescription>
          </Alert>
        ) : null}
        {reason ? (
          <p className="text-sm text-muted-foreground">
            {t(`egress.report.empty.${reason}`)}
          </p>
        ) : null}
        {canAllow && !parsed ? (
          <p role="alert" className="text-sm text-destructive">
            {t('egress.rules.portsError')}
          </p>
        ) : null}
        {add.error ? (
          <p role="alert" className="text-sm text-destructive">
            {add.error.message}
          </p>
        ) : null}
        {report && !reason ? (
          <div className="max-h-80 overflow-auto">
            <table className="w-full text-sm">
              <thead className="text-left text-xs text-muted-foreground">
                <tr>
                  <th scope="col" className="py-1 pr-3 font-medium">
                    {t('egress.report.columns.name')}
                  </th>
                  <th scope="col" className="py-1 pr-3 font-medium">
                    {t('egress.report.columns.count')}
                  </th>
                  <th scope="col" className="py-1 pr-3 font-medium">
                    {t('egress.report.columns.firstSeen')}
                  </th>
                  <th scope="col" className="py-1 pr-3 font-medium">
                    {t('egress.report.columns.lastSeen')}
                  </th>
                  <th scope="col" className="py-1 font-medium">
                    {t('egress.report.columns.verdict')}
                  </th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border">
                {report.names.map((n) => (
                  <tr key={n.name}>
                    <td className="py-1.5 pr-3 font-mono break-all">
                      {n.name}
                    </td>
                    <td className="py-1.5 pr-3 tabular-nums">{n.count}</td>
                    <td className="py-1.5 pr-3 whitespace-nowrap">
                      {formatDate(n.first_seen, n.first_seen)}
                    </td>
                    <td className="py-1.5 pr-3 whitespace-nowrap">
                      {formatDate(n.last_seen, n.last_seen)}
                    </td>
                    <td className="py-1.5">
                      <span className="flex items-center justify-between gap-2">
                        <Badge variant={n.would_deny ? 'warning' : 'success'}>
                          {n.would_deny
                            ? t('egress.report.denied')
                            : t('egress.report.allowed')}
                        </Badge>
                        {n.would_deny && canWrite ? (
                          <Button
                            type="button"
                            size="sm"
                            variant="outline"
                            writeAction
                            disabled={!parsed || add.isPending}
                            aria-label={t('egress.report.addLabel', {
                              host: n.name,
                            })}
                            onClick={() => {
                              allow(n.name)
                            }}
                          >
                            {t('egress.report.add')}
                          </Button>
                        ) : null}
                      </span>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : null}
        {report?.truncated ? (
          <p className="text-xs text-muted-foreground">
            {t('egress.report.truncated', { hidden: report.truncated })}
          </p>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: cb86677863fc
