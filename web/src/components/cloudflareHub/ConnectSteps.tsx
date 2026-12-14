import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { buttonVariants, Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { createTokenUrl } from '@/lib/cloudflareHub'
import {
  useConnectCloudflare,
  type CloudflarePermission,
} from '../../queries/cloudflareHub'

function Step({
  n,
  label,
  children,
}: Readonly<{ n: number; label: string; children: React.ReactNode }>) {
  return (
    <li className="grid content-start gap-2 rounded-lg bg-muted/40 p-3">
      <p className="flex items-center gap-2 text-sm font-medium">
        <span className="grid size-5 place-items-center rounded bg-muted text-xs tabular-nums">
          {n}
        </span>
        {label}
      </p>
      {children}
    </li>
  )
}

export function ConnectSteps({
  tokenUrl,
  disabled,
  permissions,
}: Readonly<{
  tokenUrl?: string
  disabled: boolean
  permissions: CloudflarePermission[]
}>) {
  const { t } = useTranslation('cloudflareHub')
  const connect = useConnectCloudflare()
  const [token, setToken] = useState('')

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!token.trim()) return
    connect.mutate(token, { onSuccess: () => setToken('') })
  }

  return (
    <form onSubmit={submit} className="grid gap-3">
      <ol className="grid gap-2 md:grid-cols-3">
        <Step n={1} label={t('step1')}>
          <a
            href={createTokenUrl(tokenUrl)}
            target="_blank"
            rel="noreferrer noopener"
            className={buttonVariants({ size: 'sm' })}
          >
            {t('createToken')}
          </a>
        </Step>
        <Step n={2} label={t('step2')}>
          <label className="grid gap-1 text-xs text-muted-foreground">
            <span className="sr-only">{t('tokenLabel')}</span>
            <Input
              type="password"
              autoComplete="off"
              spellCheck={false}
              value={token}
              disabled={disabled}
              onChange={(e) => setToken(e.target.value)}
              placeholder={t('tokenPlaceholder')}
              aria-label={t('tokenLabel')}
              className="h-8 text-sm"
            />
          </label>
        </Step>
        <Step n={3} label={t('step3')}>
          <Button
            type="submit"
            size="sm"
            variant="outline"
            disabled={disabled || !token.trim() || connect.isPending}
          >
            {connect.isPending ? t('connecting') : t('connect')}
          </Button>
        </Step>
      </ol>
      {connect.isError ? (
        <p role="alert" className="text-xs text-destructive">
          {connect.error.message}
        </p>
      ) : null}
      {permissions.length > 0 ? (
        <ul aria-label={t('recommended')} className="flex flex-wrap gap-1.5">
          {permissions.map((p) => (
            <li key={p.name}>
              <Badge variant={p.optional ? 'muted' : 'outline'}>
                {p.name}
                {p.optional ? ` (${t('optional')})` : ''}
              </Badge>
            </li>
          ))}
        </ul>
      ) : null}
    </form>
  )
}

// ref: b240dd871b5c
