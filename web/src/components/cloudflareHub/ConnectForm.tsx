import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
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

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!token.trim()) return
    connect.mutate(token, {
      onSuccess: () => {
        setToken('')
        onDone?.()
      },
    })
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
            onChange={(e) => setToken(e.target.value)}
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
    </form>
  )
}

// ref: dd0b88ada663
