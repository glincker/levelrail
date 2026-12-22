import { useState, type FormEvent } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { CircleXGlassIcon, PlusGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { TerminalCopyButton } from '@/components/ui/terminal-block'
import { toast } from '@/components/ui/toast'
import {
  useAppWorkloadIdentity,
  useSetAppWorkloadIdentity,
  type TrustSnippet,
} from '../queries/appWorkloadIdentity'
import { ClipReveal } from '@/components/ui/ClipReveal'

const PROVIDER_LABEL: Record<TrustSnippet['provider'], string> = {
  aws: 'AWS',
  gcp: 'GCP',
  azure: 'Azure',
  vault: 'Vault',
}

function Fact({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex min-w-0 items-center gap-2">
      <span className="shrink-0 text-xs text-muted-foreground">{label}</span>
      <code className="min-w-0 flex-1 truncate font-mono text-xs">
        <ClipReveal text={value} />
        {value}
      </code>
      <TerminalCopyButton text={value} variant="ghost" />
    </div>
  )
}

// Lets this app prove who it is to AWS, GCP, Azure or Vault with short lived signed tokens.
export function AppWorkloadIdentityCard({ appName }: { appName: string }) {
  const t = useUntypedNamespaceT('appWorkloadIdentity')
  const current = useAppWorkloadIdentity(appName)
  const save = useSetAppWorkloadIdentity(appName)
  const [draft, setDraft] = useState('')
  const data = current.data
  const audiences = data?.audiences ?? []
  const busy = !data || save.isPending

  const apply = (patch: { enabled?: boolean; audiences?: string[] }) =>
    save.mutate(patch, {
      onSuccess: () => toast.add({ title: t('saved'), type: 'success' }),
      onError: (err: Error) =>
        toast.add({
          title: t('failed'),
          description: err.message,
          type: 'error',
        }),
    })

  const add = (e: FormEvent) => {
    e.preventDefault()
    const next = draft.trim()
    if (!next || audiences.includes(next)) return
    apply({ audiences: [...audiences, next] })
    setDraft('')
  }

  const canEnable = data?.configured === true && audiences.length > 0
  const trust = data?.trust ?? []

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
        <CardDescription>{t('description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        <label className="flex items-center gap-2 text-sm">
          <Switch
            size="sm"
            checked={data?.enabled ?? false}
            disabled={busy || (!data?.enabled && !canEnable)}
            onCheckedChange={(on) => apply({ enabled: on })}
          />
          {t('enable')}
        </label>
        {data && !data.configured ? (
          <p role="status" className="text-xs text-muted-foreground">
            {t('notConfigured')}
          </p>
        ) : null}
        {data && data.configured && audiences.length === 0 ? (
          <p className="text-xs text-muted-foreground">{t('needAudience')}</p>
        ) : null}

        <form onSubmit={add} className="flex flex-wrap items-center gap-2">
          <Input
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            placeholder={t('audiencePlaceholder')}
            aria-label={t('audience')}
            disabled={busy}
            className="min-w-48 flex-1 font-mono text-xs"
          />
          <Button
            type="submit"
            size="sm"
            variant="outline"
            disabled={busy || draft.trim() === ''}
          >
            <PlusGlassIcon size="1.2em" aria-hidden="true" />
            {t('add')}
          </Button>
        </form>
        {audiences.length > 0 ? (
          <ul aria-label={t('audiences')} className="flex flex-wrap gap-1.5">
            {audiences.map((a) => (
              <li
                key={a}
                className="flex items-center gap-1 rounded-md border px-2 py-0.5 font-mono text-xs"
              >
                {a}
                <button
                  type="button"
                  disabled={busy || (data?.enabled && audiences.length === 1)}
                  onClick={() =>
                    apply({ audiences: audiences.filter((x) => x !== a) })
                  }
                  aria-label={t('remove', { audience: a })}
                  className="rounded-sm text-muted-foreground hover:text-foreground focus-visible:ring-2 focus-visible:ring-(--glinr-accent-solid) disabled:opacity-50"
                >
                  <CircleXGlassIcon size="1.2em" aria-hidden="true" />
                </button>
              </li>
            ))}
          </ul>
        ) : null}

        {data?.configured ? (
          <div className="space-y-1">
            {data.issuer_url ? (
              <Fact label={t('issuer')} value={data.issuer_url} />
            ) : null}
            <Fact label={t('subject')} value={data.subject} />
            {data.mount_path ? (
              <Fact label={t('mount')} value={data.mount_path} />
            ) : null}
          </div>
        ) : null}

        {trust[0] ? (
          <Tabs defaultValue={trust[0].provider}>
            <TabsList aria-label={t('trust')}>
              {trust.map((s) => (
                <TabsTrigger key={s.provider} value={s.provider}>
                  {PROVIDER_LABEL[s.provider] ?? s.provider}
                </TabsTrigger>
              ))}
            </TabsList>
            {trust.map((s) => (
              <TabsContent key={s.provider} value={s.provider}>
                <div className="flex items-center justify-between gap-2">
                  <span className="text-xs text-muted-foreground">
                    {s.title}
                  </span>
                  <TerminalCopyButton text={s.body} />
                </div>
                <pre className="mt-1 max-h-64 overflow-auto rounded-md bg-(--glinr-surface-sunken) p-2 font-mono text-xs">
                  {s.body}
                </pre>
              </TabsContent>
            ))}
          </Tabs>
        ) : null}
      </CardContent>
    </Card>
  )
}

export default AppWorkloadIdentityCard

// ref: 6131c19179c6
