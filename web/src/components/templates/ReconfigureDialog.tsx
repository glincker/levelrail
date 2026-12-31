import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Textarea } from '@/components/ui/textarea'
import { ApiError, readErrorMessage } from '../../lib/apiError'

type Field = {
  key: string
  label?: string
  secret?: boolean
  value?: string
  generated?: boolean
  editable: boolean
  file?: boolean
}

export type ReconfigureForm = {
  revision: number
  fields: Field[]
  domains: { service: string; value: string }[]
}

type Result = {
  applied: boolean
  changes?: { path: string; from: string; to: string }[]
  kept?: string[]
  status?: string
  message?: string
}

async function send<T>(url: string, init?: RequestInit) {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(res.status, await readErrorMessage(res, res.statusText))
  }
  return (await res.json()) as T
}

export function ReconfigureDialog({ appId }: { appId: string }) {
  const { t } = useTranslation('compose')
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  // Only touched inputs are sent.
  const [env, setEnv] = useState<Record<string, string>>({})
  const [domains, setDomains] = useState<Record<string, string>>({})
  const url = `/api/v1/apps/${encodeURIComponent(appId)}/template-reconfigure`
  const form = useQuery({
    queryKey: ['templateReconfigure', appId],
    queryFn: () => send<ReconfigureForm>(url),
    enabled: open,
  })
  const submit = useMutation({
    mutationFn: (dryRun: boolean) =>
      send<Result>(url, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          env,
          domains,
          revision: form.data?.revision,
          dry_run: dryRun,
        }),
      }),
    onSuccess: (res) => {
      if (res.applied) void queryClient.invalidateQueries()
    },
  })
  const result = submit.data
  const dirty = Object.keys(env).length + Object.keys(domains).length > 0
  const error = submit.error

  return (
    <ModalShell
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (!next) {
          setEnv({})
          setDomains({})
          submit.reset()
        }
      }}
      keepOpenOnOutsidePress
      size="md"
      title={t('reconfigure.title', { app: appId })}
      subtitle={t('reconfigure.description')}
      trigger={
        <Button type="button" size="sm" variant="outline">
          {t('reconfigure.open')}
        </Button>
      }
    >
      <div className="space-y-3 text-sm">
        {form.isError && !form.data ? (
          <LoadError error={form.error} onRetry={() => void form.refetch()} />
        ) : null}
        {form.data?.fields.map((f) => (
          <label key={f.key} className="grid gap-1">
            {f.label ?? f.key}
            {f.file ? (
              <Textarea
                className="min-h-32 font-mono text-xs"
                disabled={!f.editable}
                value={env[f.key] ?? f.value ?? ''}
                placeholder={
                  !f.editable
                    ? t('reconfigure.handEdited')
                    : f.secret
                      ? t('reconfigure.keep')
                      : undefined
                }
                onChange={(e) => {
                  setEnv((cur) => ({ ...cur, [f.key]: e.target.value }))
                  submit.reset()
                }}
              />
            ) : (
              <Input
                type={f.secret ? 'password' : 'text'}
                disabled={!f.editable}
                value={env[f.key] ?? f.value ?? ''}
                placeholder={
                  !f.editable
                    ? t('reconfigure.handEdited')
                    : f.generated || f.secret
                      ? t('reconfigure.keep')
                      : undefined
                }
                onChange={(e) => {
                  setEnv((cur) => ({ ...cur, [f.key]: e.target.value }))
                  submit.reset()
                }}
              />
            )}
          </label>
        ))}
        {form.data?.domains.map((d) => (
          <label key={d.service} className="grid gap-1">
            {t('reconfigure.domain', { service: d.service })}
            <Input
              value={domains[d.service] ?? d.value}
              onChange={(e) => {
                setDomains((cur) => ({
                  ...cur,
                  [d.service]: e.target.value.trim(),
                }))
                submit.reset()
              }}
            />
          </label>
        ))}
        {result ? (
          <div role="status" className="space-y-1">
            {result.status === 'held' ? <p>{result.message}</p> : null}
            {result.applied ? <p>{t('reconfigure.applied')}</p> : null}
            {result.status !== 'held' && !result.changes?.length ? (
              <p>{t('reconfigure.noChange')}</p>
            ) : null}
            {result.changes?.map((c) =>
              c.from.includes('\n') || c.to.includes('\n') ? (
                <div key={c.path} className="font-mono text-xs">
                  <p>{c.path}</p>
                  <pre className="max-h-32 overflow-auto text-destructive">
                    {c.from}
                  </pre>
                  <pre className="max-h-32 overflow-auto">{c.to}</pre>
                </div>
              ) : (
                <p key={c.path} className="break-all font-mono text-xs">
                  {c.path}: {c.from} {'->'} {c.to}
                </p>
              ),
            )}
            {result.kept?.map((p) => (
              <p key={p} className="text-muted-foreground">
                {t('reconfigure.kept', { path: p })}
              </p>
            ))}
          </div>
        ) : null}
        {error ? (
          <p role="alert" className="text-destructive">
            {error.message}
          </p>
        ) : null}
      </div>
      <ModalFooter>
        <Button
          type="button"
          variant="outline"
          disabled={!dirty || submit.isPending}
          onClick={() => submit.mutate(true)}
        >
          {t('reconfigure.preview')}
        </Button>
        <Button
          type="button"
          disabled={
            !result?.changes?.length || result.applied || submit.isPending
          }
          onClick={() => submit.mutate(false)}
        >
          {t('reconfigure.apply')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}

// ref: 030cf80742b0
