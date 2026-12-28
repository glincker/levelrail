import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { apiRequest } from '../../lib/apiRequest'
import { useApiMutation } from '../../queries/useApiMutation'

interface ProcessPlan {
  processes: {
    name: string
    manager: string
    runtime: string
    command: string
    port?: number
    env_names?: string[]
  }[]
  notes: string[]
}

const FIELDS = ['host', 'user', 'fingerprint'] as const

/** Preview of the PM2 and systemd apps on an old server. Nothing there changes. */
export function ProcessImport() {
  const { t } = useTranslation('processImport')
  const [form, setForm] = useState({
    host: '',
    user: 'root',
    fingerprint: '',
    private_key: '',
  })
  const scan = useApiMutation({
    invalidate: [],
    fn: () =>
      apiRequest<ProcessPlan>('/api/v1/imports/processes', {
        fallbackMessage: t('title'),
        method: 'POST',
        body: { ssh: form },
      }),
  })
  return (
    <section className="space-y-3 rounded-lg border p-4 text-sm">
      <h2 className="font-medium">{t('title')}</h2>
      <p className="text-muted-foreground">{t('hint')}</p>
      <form
        className="space-y-2"
        onSubmit={(e) => {
          e.preventDefault()
          scan.mutate(undefined)
        }}
      >
        {FIELDS.map((f) => (
          <label key={f} className="block space-y-1">
            <span>{t(f)}</span>
            <Input
              required
              value={form[f]}
              onChange={(e) => {
                setForm({ ...form, [f]: e.target.value })
              }}
            />
          </label>
        ))}
        <label className="block space-y-1">
          <span>{t('key')}</span>
          <Textarea
            required
            rows={4}
            value={form.private_key}
            onChange={(e) => {
              setForm({ ...form, private_key: e.target.value })
            }}
          />
        </label>
        {scan.error ? <ApiErrorAlert error={scan.error} /> : null}
        <Button type="submit" size="sm" disabled={scan.isPending}>
          {scan.isPending ? t('scanning') : t('scan')}
        </Button>
      </form>
      {scan.data ? (
        <div className="space-y-2">
          <p>{t('found', { count: scan.data.processes.length })}</p>
          <ul className="divide-y divide-border">
            {scan.data.processes.map((p) => (
              <li key={`${p.manager}:${p.name}`} className="py-2">
                <p className="font-medium">
                  {p.name}{' '}
                  <span className="text-muted-foreground">
                    {p.manager} · {p.runtime}
                    {p.port ? ` · ${String(p.port)}` : ''}
                  </span>
                </p>
                <code className="block break-all text-xs">{p.command}</code>
                {p.env_names?.length ? (
                  <p className="break-all text-xs text-muted-foreground">
                    {p.env_names.join(', ')}
                  </p>
                ) : null}
              </li>
            ))}
          </ul>
          {scan.data.notes.map((n) => (
            <p key={n} className="text-muted-foreground">
              {n}
            </p>
          ))}
        </div>
      ) : null}
    </section>
  )
}

// ref: d419f69de6ac
