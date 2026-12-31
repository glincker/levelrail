import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { apiRequest } from '../../lib/apiRequest'
import { useHostStepUp } from '../../hooks/useHostStepUp'
import { useApiMutation } from '../../queries/useApiMutation'
import { HostStepUpDialog } from './HostStepUpDialog'

interface GpuSetup {
  supported: boolean
  installed: boolean
  warning?: string
  steps: string[]
  run: { status?: string; step?: string; error?: string }
}

const POLL_MS = 3000

export function GpuSetupCard({ nodeId }: { nodeId: string }) {
  const { t } = useTranslation('hostFixes')
  const url = `/api/v1/nodes/${encodeURIComponent(nodeId)}/gpu-setup`
  const key = ['gpu-setup', nodeId] as const
  const options = { fallbackMessage: t('gpu.failed') }
  const setup = useQuery({
    queryKey: key,
    queryFn: ({ signal }) => apiRequest<GpuSetup>(url, { ...options, signal }),
    retry: false,
    refetchInterval: (q) =>
      q.state.data?.run.status === 'running' ? POLL_MS : false,
  })
  const stepUp = useHostStepUp()
  const start = useApiMutation({
    fn: () =>
      stepUp.run(() =>
        apiRequest(url, {
          ...options,
          method: 'POST',
          body: { confirm: true },
        }),
      ),
    invalidate: [key],
  })
  const data = setup.data
  if (!data || (!data.supported && !data.run.status)) return null
  const running = data.run.status === 'running'
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('gpu.title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-2 text-sm">
        <ol className="list-decimal pl-5 text-muted-foreground">
          {data.steps.map((s) => (
            <li key={s}>{s}</li>
          ))}
        </ol>
        <p>{data.warning}</p>
        {data.supported ? (
          <Button
            type="button"
            size="sm"
            disabled={running || start.isPending}
            onClick={() => start.mutate()}
          >
            {running ? t('gpu.running') : t('gpu.install')}
          </Button>
        ) : null}
        {data.run.status ? (
          <p className="break-words text-muted-foreground">
            {data.run.status} {data.run.step} {data.run.error}
          </p>
        ) : null}
        {start.error ? <ApiErrorAlert error={start.error} /> : null}
        <HostStepUpDialog waiting={stepUp.waiting} />
      </CardContent>
    </Card>
  )
}

// ref: f7a8d18f18d1
