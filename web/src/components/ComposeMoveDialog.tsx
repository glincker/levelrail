import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { DialogTrigger } from '@/components/ui/dialog'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { ApiError } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { useNodeListOptional } from '../queries/nodes'
import { DatabaseLinkList, type DatabaseLinkPlan } from './ComposeCloneDialog'

type ServicePreview = {
  resource: string
  volumes: string[]
  downtime: boolean
  refusal?: string
}

export type ComposeMovePreview = {
  allowed: boolean
  services: ServicePreview[]
  database_links?: DatabaseLinkPlan[]
}

type ComposeMove = { status: string; phase?: string; detail?: string }

const POLL_MS = 3000

const send = <T,>(
  url: string,
  options?: { method?: string; body?: unknown; signal?: AbortSignal },
) => apiRequest<T>(url, { ...options, fallbackMessage: 'compose move failed' })

export function ComposeMoveDialog({ appId }: { appId: string }) {
  const { t } = useTranslation('compose')
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const [target, setTarget] = useState('')
  const nodes = useNodeListOptional()
  const url = `/api/v1/apps/${encodeURIComponent(appId)}/compose/move`
  const preview = useMutation({
    mutationFn: (node: string) =>
      send<ComposeMovePreview>(
        `${url}/preview?node_id=${encodeURIComponent(node)}`,
      ),
  })
  const start = useMutation({
    mutationFn: () =>
      send<ComposeMove>(url, {
        method: 'POST',
        body: { node_id: target },
      }),
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: ['composeMove', appId] }),
  })
  const move = useQuery({
    queryKey: ['composeMove', appId],
    // A stack that was never moved answers 404, which is not an error here.
    queryFn: async ({ signal }) => {
      try {
        return await send<ComposeMove>(url, { signal })
      } catch (err) {
        if (err instanceof ApiError && err.status === 404) return null
        throw err
      }
    },
    enabled: open,
    refetchInterval: (q) =>
      q.state.data?.status === 'running' ? POLL_MS : false,
  })
  const running = move.data?.status === 'running'
  const cancel = useMutation({
    mutationFn: () => send<ComposeMove>(url, { method: 'DELETE' }),
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: ['composeMove', appId] }),
  })
  const error = start.error ?? cancel.error ?? preview.error

  return (
    <ModalShell
      open={open}
      onOpenChange={setOpen}
      size="md"
      title={t('move.title', { app: appId })}
      subtitle={t('move.description')}
      trigger={
        <DialogTrigger
          render={<Button type="button" size="sm" variant="outline" />}
        >
          {t('move.open')}
        </DialogTrigger>
      }
    >
      <div className="space-y-3 text-sm">
        <label className="grid gap-1">
          {t('move.target')}
          <select
            className="h-9 rounded-md border border-input bg-background px-2"
            value={target}
            onChange={(e) => {
              setTarget(e.target.value)
              start.reset()
              if (e.target.value) preview.mutate(e.target.value)
              else preview.reset()
            }}
          >
            <option value="">{t('move.pick')}</option>
            {(nodes.data ?? []).map((n) => (
              <option key={n.id} value={n.id}>
                {n.name}
              </option>
            ))}
          </select>
        </label>
        {preview.data ? (
          <ul className="space-y-1">
            {preview.data.services.length === 0 ? (
              <li>{t('move.alreadyThere')}</li>
            ) : null}
            {preview.data.services.map((s) => (
              <li key={s.resource}>
                <span className="font-medium">{s.resource}</span>{' '}
                <span className="text-muted-foreground">
                  {t('move.volumes', { n: s.volumes.length })}
                </span>
                {s.refusal ? (
                  <p className="text-destructive">{s.refusal}</p>
                ) : null}
              </li>
            ))}
          </ul>
        ) : null}
        <DatabaseLinkList links={preview.data?.database_links} />
        {move.data ? (
          <p role="status">
            {t(`move.status.${move.data.status}`)}
            {move.data.phase ? ` (${move.data.phase})` : null}
            {move.data.detail ? `: ${move.data.detail}` : null}
          </p>
        ) : null}
        {error ? (
          <p role="alert" className="text-destructive">
            {error.message}
          </p>
        ) : null}
      </div>
      <ModalFooter>
        {running ? (
          <Button
            type="button"
            variant="outline"
            disabled={cancel.isPending}
            onClick={() => cancel.mutate()}
          >
            {t('move.cancel')}
          </Button>
        ) : null}
        <Button
          type="button"
          disabled={!preview.data?.allowed || start.isPending || running}
          onClick={() => start.mutate()}
        >
          {t('move.submit')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}

// ref: f2eb2715d4cc
