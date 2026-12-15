import { useState, type FormEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { buttonVariants, Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { createTokenUrl } from '@/lib/cloudflareHub'
import {
  useConnectCloudflare,
  type CloudflarePermission,
} from '../../queries/cloudflareHub'
import { CopyChip } from './CopyChip'

export const TOKEN_INPUT_ID = 'cf-token-input'

function Step({
  n,
  label,
  children,
}: Readonly<{ n: number; label: string; children: ReactNode }>) {
  return (
    <li className="grid content-start gap-3 rounded-xl bg-muted/50 p-4">
      <p className="flex items-center gap-3">
        <span className="text-3xl leading-none font-semibold text-muted-foreground tabular-nums">
          {n}
        </span>
        <span className="text-sm font-medium">{label}</span>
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
    connect.mutate({ token }, { onSuccess: () => setToken('') })
  }

  return (
    <form onSubmit={submit} className="grid gap-3">
      <ol className="grid gap-2 md:grid-cols-3">
        <Step n={1} label={t('step1')}>
          <a
            href={createTokenUrl(tokenUrl)}
            target="_blank"
            rel="noreferrer noopener"
            className={`${buttonVariants({ size: 'sm' })} w-fit`}
          >
            {t('createToken')}
          </a>
        </Step>
        <Step n={2} label={t('step2')}>
          <Input
            id={TOKEN_INPUT_ID}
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
        </Step>
        <Step n={3} label={t('step3')}>
          <Button
            type="submit"
            size="sm"
            className="w-fit"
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
        <div className="grid gap-1.5">
          <p className="text-xs text-muted-foreground">{t('recommended')}</p>
          <ul aria-label={t('recommended')} className="flex flex-wrap gap-1.5">
            {permissions.map((p) => (
              <li key={p.name}>
                <CopyChip
                  scope={p.optional ? `${p.name} (${t('optional')})` : p.name}
                />
              </li>
            ))}
          </ul>
        </div>
      ) : null}
    </form>
  )
}

// ref: dd0b88ada663

// ref: b240dd871b5c
