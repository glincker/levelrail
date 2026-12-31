import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { ApiError, readErrorMessage } from '@/lib/apiError'
import { formatDateTime } from '@/lib/formatDate'

interface Gate {
  configured: boolean
  url: string
  timeout_seconds: number
  on_timeout: string
  signing_secret?: string
  runs: {
    deploy_id: string
    status: string
    allowed: boolean
    reason: string
    created_at: string
  }[]
}

interface Draft {
  url: string
  timeout_seconds: number
  on_timeout: string
}

async function request(path: string, method = 'GET', body?: unknown) {
  const res = await fetch(path, {
    method,
    headers: body ? { 'Content-Type': 'application/json' } : undefined,
    body: body ? JSON.stringify(body) : undefined,
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `deploy gate failed: ${res.status}`),
    )
  }
  return res.status === 204 ? null : ((await res.json()) as Gate)
}

export function ExternalGateCard({ appName }: { appName: string }) {
  const t = useUntypedNamespaceT('deployGate')
  const queryClient = useQueryClient()
  const path = `/api/v1/apps/${encodeURIComponent(appName)}/deploy-gate`
  const queryKey = ['deploy-gate', appName]
  const gate = useQuery({
    queryKey,
    queryFn: () => request(path),
    retry: false,
  })
  const [draft, setDraft] = useState<Draft | null>(null)
  const form: Draft = draft ?? {
    url: gate.data?.url ?? '',
    timeout_seconds: gate.data?.timeout_seconds || 30,
    on_timeout: gate.data?.on_timeout || 'fail',
  }
  const act = useMutation<Gate | null, ApiError, 'save' | 'remove'>({
    mutationFn: (action) =>
      action === 'save' ? request(path, 'PUT', form) : request(path, 'DELETE'),
    onSuccess: async () => {
      setDraft(null)
      await queryClient.invalidateQueries({ queryKey })
    },
  })

  return (
    <details className="rounded-lg border p-4 text-sm">
      <summary className="cursor-pointer font-medium">{t('title')}</summary>
      <form
        className="mt-3 max-w-xl space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          act.mutate('save')
        }}
      >
        <p className="text-muted-foreground">{t('help')}</p>
        <label className="block space-y-1">
          <span>{t('url')}</span>
          <Input
            type="url"
            required
            value={form.url}
            onChange={(e) => {
              setDraft({ ...form, url: e.target.value })
            }}
          />
        </label>
        <label className="block space-y-1">
          <span>{t('timeout')}</span>
          <Input
            type="number"
            min={1}
            max={120}
            value={form.timeout_seconds}
            onChange={(e) => {
              setDraft({ ...form, timeout_seconds: Number(e.target.value) })
            }}
          />
        </label>
        <label className="block space-y-1">
          <span>{t('onTimeout')}</span>
          <select
            className="w-full rounded-md border bg-background px-2 py-1.5"
            value={form.on_timeout}
            onChange={(e) => {
              setDraft({ ...form, on_timeout: e.target.value })
            }}
          >
            <option value="fail">{t('fail')}</option>
            <option value="pass">{t('pass')}</option>
          </select>
        </label>
        <div className="flex gap-2">
          <Button type="submit" size="sm" disabled={act.isPending}>
            {t('save')}
          </Button>
          {gate.data?.configured ? (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              disabled={act.isPending}
              onClick={() => {
                act.mutate('remove')
              }}
            >
              {t('remove')}
            </Button>
          ) : null}
        </div>
        <div aria-live="polite">
          {act.data?.signing_secret ? (
            <p className="break-all">
              {t('secret')}{' '}
              <code className="select-all font-mono text-xs">
                {act.data.signing_secret}
              </code>
            </p>
          ) : null}
          {gate.isError ? (
            <LoadError error={gate.error} onRetry={() => void gate.refetch()} />
          ) : null}
          {act.isError ? (
            <p className="text-destructive">{act.error.message}</p>
          ) : null}
        </div>
      </form>
      {gate.data?.runs.length ? (
        <>
          <h3 className="mt-3 font-medium">{t('runs')}</h3>
          <ul className="mt-1 space-y-1">
            {gate.data.runs.slice(0, 5).map((run) => (
              <li key={`${run.created_at}-${run.deploy_id}`}>
                <span className={run.allowed ? '' : 'text-destructive'}>
                  {run.status}
                </span>{' '}
                <span className="text-muted-foreground">
                  {formatDateTime(new Date(run.created_at))} {run.reason}
                </span>
              </li>
            ))}
          </ul>
        </>
      ) : null}
    </details>
  )
}

// ref: 1bdbd113fbbe
