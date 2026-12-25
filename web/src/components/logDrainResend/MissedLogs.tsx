import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  useLogResend,
  useMissedLogs,
  useStartLogResend,
  useStopLogResend,
} from '../../queries/logDrainResend'
import { formatDateTime } from '../../lib/formatDate'

export function MissedLogs({ appName }: { appName: string }) {
  const { t } = useTranslation('logDrainResend')
  const { data: plan } = useMissedLogs(appName)
  const { data: run } = useLogResend(appName)
  const start = useStartLogResend(appName)
  const stop = useStopLogResend(appName)

  const running = run?.state === 'running'
  const lines = plan?.lines ?? 0
  const finished = run !== undefined && run.state !== 'idle' && !running
  if (!plan || (!running && !finished && lines === 0)) return null

  const time = (value?: string) => formatDateTime(value)
  const error = start.error ?? stop.error

  return (
    <div className="space-y-2 rounded-lg border p-4 text-sm">
      {lines > 0 && !running ? (
        <>
          <p className="font-medium">
            {t('missed', {
              count: lines,
              first: time(plan.first),
              last: time(plan.last),
            })}
          </p>
          <p className="text-muted-foreground">
            {plan.host ? t('plan', { host: plan.host }) : t('planHidden')}
          </p>
          {plan.expired ? (
            <p className="text-muted-foreground">{t('expired')}</p>
          ) : null}
          {lines > plan.max_lines ? (
            <p className="text-muted-foreground">
              {t('limit', { count: plan.max_lines })}
            </p>
          ) : null}
        </>
      ) : null}
      <div role="status">
        {running ? (
          <p>{t('progress', { sent: run.sent, total: run.total })}</p>
        ) : null}
        {finished ? (
          <p>{t(`state.${run.state}`, { sent: run.sent, total: run.total })}</p>
        ) : null}
        {finished && run.error ? (
          <p className="text-destructive">{run.error}</p>
        ) : null}
      </div>
      {error ? (
        <p role="alert" className="text-destructive">
          {error.message}
        </p>
      ) : null}
      {running ? (
        <Button
          size="sm"
          variant="outline"
          disabled={stop.isPending}
          onClick={() => stop.mutate()}
        >
          {t('stop')}
        </Button>
      ) : lines > 0 ? (
        <Button
          size="sm"
          disabled={start.isPending}
          onClick={() => start.mutate(plan.plan_id)}
        >
          {t('send')}
        </Button>
      ) : null}
    </div>
  )
}

// ref: 9f25ba74e462
