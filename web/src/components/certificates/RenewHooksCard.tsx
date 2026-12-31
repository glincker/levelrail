import { LoadError } from '@/components/LoadError'
import { useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ApiError } from '../../lib/apiError'
import { renewHookCommands } from '../../lib/certHub'
import { activeClient } from '../../lib/cliCommand'
import {
  renewHooksQueryOptions,
  useTestRenewHook,
} from '../../queries/tlsRenewHooks'
import { HelpLink } from '../HelpLink'
import { CommandBlock } from '../ui/code-block'
import { RuntimeNumberSettings } from './RuntimeNumberSettings'

const SETTING_KEYS = ['tls.renewal_watch.interval_seconds']
const DOCS = '/domain-certificates#do-something-when-a-certificate-renews'

function TestForm({ hosts }: { hosts: readonly string[] }) {
  const { t } = useTranslation('https')
  const test = useTestRenewHook()
  const [host, setHost] = useState('')
  const cooling = test.error instanceof ApiError && test.error.status === 429

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (host.trim()) test.mutate(host.trim())
  }

  return (
    <form onSubmit={submit} className="space-y-1">
      <div className="flex gap-2">
        <Input
          list="renew-hook-hosts"
          value={host}
          aria-label={t('renewHooks.host')}
          placeholder={t('renewHooks.host')}
          onChange={(e) => {
            setHost(e.target.value)
            test.reset()
          }}
        />
        <datalist id="renew-hook-hosts">
          {hosts.map((h) => (
            <option key={h} value={h} />
          ))}
        </datalist>
        <Button
          type="submit"
          size="sm"
          variant="outline"
          writeAction
          disabled={!host.trim() || test.isPending}
        >
          {t('renewHooks.test')}
        </Button>
      </div>
      {test.isError ? (
        <p role="alert" className="text-xs text-tone-danger">
          {cooling ? t('renewHooks.cooldown') : test.error.message}
        </p>
      ) : test.isSuccess ? (
        <p role="status" className="text-xs text-tone-success">
          {t('renewHooks.sent')}
        </p>
      ) : null}
    </form>
  )
}

/** Webhooks and pipelines that run when a certificate renews. */
export function RenewHooksCard({ hosts }: { hosts: readonly string[] }) {
  const { t } = useTranslation('https')
  const hooks = useQuery(renewHooksQueryOptions())
  const [settingsOpen, setSettingsOpen] = useState(false)
  const items = [
    ...(hooks.data?.webhooks ?? []).map((w) => ({
      ...w,
      kind: 'webhook' as const,
      hosts: [] as string[],
    })),
    ...(hooks.data?.pipelines ?? []).map((p) => ({
      ...p,
      kind: 'pipeline' as const,
      hosts: p.hosts ?? [],
    })),
  ]
  const forbidden =
    hooks.error instanceof ApiError && hooks.error.status === 403

  return (
    <section
      aria-labelledby="renew-hooks-title"
      className="space-y-2 rounded-lg border border-border bg-card p-3"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="renew-hooks-title" className="text-sm font-semibold">
          {t('renewHooks.title')}
        </h2>
        <HelpLink path={DOCS} label={t('renewHooks.howTo')} variant="inline" />
      </div>
      {hooks.isError ? (
        forbidden ? (
          <p role="alert" className="text-xs text-tone-danger">
            {t('renewHooks.rootOnly')}
          </p>
        ) : (
          <LoadError error={hooks.error} onRetry={() => void hooks.refetch()} />
        )
      ) : hooks.data && items.length === 0 ? (
        <p className="text-xs text-muted-foreground">{t('renewHooks.empty')}</p>
      ) : null}
      {items.length > 0 ? (
        <ul className="max-h-32 divide-y divide-border overflow-y-auto text-xs">
          {items.map((i) => (
            <li key={i.id} className="flex flex-wrap items-center gap-2 py-1">
              <Badge variant="outline">{t(`renewHooks.kind.${i.kind}`)}</Badge>
              <span className="font-medium">{i.name}</span>
              <span className="min-w-0 flex-1 break-words text-muted-foreground">
                {i.hosts.length > 0
                  ? i.hosts.join(', ')
                  : t('renewHooks.allHosts')}
              </span>
              {i.enabled ? null : (
                <Badge variant="muted">{t('renewHooks.disabled')}</Badge>
              )}
            </li>
          ))}
        </ul>
      ) : null}
      {hooks.data ? <TestForm hosts={hosts} /> : null}
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs">
        <Link to="/settings/event-webhooks" className="underline">
          {t('renewHooks.channels')}
        </Link>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          aria-expanded={settingsOpen}
          onClick={() => {
            setSettingsOpen((o) => !o)
          }}
        >
          {t('served.settings')}
        </Button>
      </div>
      {settingsOpen ? <RuntimeNumberSettings keys={SETTING_KEYS} /> : null}
      {renewHookCommands(activeClient()).map((c) => (
        <CommandBlock
          key={c.id}
          code={c.command}
          wrap
          className="p-1.5 text-xs"
        />
      ))}
    </section>
  )
}

// ref: 156507475304
