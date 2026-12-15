import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ApiError } from '@/lib/apiError'
import { createTokenUrl } from '@/lib/cloudflareHub'
import { useConnectCloudflare } from '../../queries/cloudflareHub'

export function ConnectForm({
  tokenUrl,
  disabled,
  replacing,
  onDone,
}: Readonly<{
  tokenUrl?: string
  disabled: boolean
  replacing: boolean
  onDone?: () => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const connect = useConnectCloudflare()
  const [token, setToken] = useState('')

  const narrower =
    connect.error instanceof ApiError && connect.error.code === 'token_narrower'

  const send = (allowNarrower: boolean) => {
    connect.mutate(
      { token, allowNarrower },
      {
        onSuccess: () => {
          setToken('')
          onDone?.()
        },
      },
    )
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!token.trim()) return
    send(false)
  }

  return (
    <form onSubmit={submit} className="grid gap-2">
      <div className="flex flex-wrap items-end gap-2">
        <label className="grid min-w-60 flex-1 gap-1 text-xs text-muted-foreground">
          {t('tokenLabel')}
          <Input
            type="password"
            autoComplete="off"
            spellCheck={false}
            value={token}
            disabled={disabled}
            onChange={(e) => {
              setToken(e.target.value)
              // A new token needs its own plan, so drop a confirm meant for the old one.
              if (connect.error) connect.reset()
            }}
            placeholder={t('tokenPlaceholder')}
            className="h-8 text-sm"
          />
        </label>
        <Button
          type="submit"
          size="sm"
          disabled={disabled || !token.trim() || connect.isPending}
        >
          {connect.isPending
            ? t('connecting')
            : replacing
              ? t('replace')
              : t('connect')}
        </Button>
        {replacing ? (
          <Button type="button" size="sm" variant="ghost" onClick={onDone}>
            {t('cancel')}
          </Button>
        ) : null}
      </div>
      <p className="text-xs text-muted-foreground">
        {t('createHint')}{' '}
        <a
          href={createTokenUrl(tokenUrl)}
          target="_blank"
          rel="noreferrer noopener"
          className="underline underline-offset-2"
        >
          {t('createLink')}
        </a>
      </p>
      {connect.isError ? (
        <p role="alert" className="text-xs text-destructive">
          {connect.error.message}
        </p>
      ) : null}
      {narrower ? (
        <div>
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={connect.isPending}
            onClick={() => send(true)}
          >
            {t('narrowerConfirm')}
          </Button>
        </div>
      ) : null}
    </form>
  )
}

// ref: dd0b88ada663
