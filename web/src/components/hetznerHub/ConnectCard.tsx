import { useState, type FormEvent } from 'react'
import { Button } from '@/components/ui/button'
import { SecretInput } from '@/components/ui/secret-input'
import { useConnectHetzner, type HetznerStatus } from '@/queries/hetznerHub'
import { useHetznerT } from './hetznerFormat'

// The token lives only in this input; it is cleared the moment the server answers.
export function ConnectCard({
  help,
  canWrite,
}: Readonly<{ help: HetznerStatus['help']; canWrite: boolean }>) {
  const t = useHetznerT()
  const connect = useConnectHetzner()
  const [token, setToken] = useState('')

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!token.trim()) return
    connect.mutate(token.trim(), { onSettled: () => setToken('') })
  }

  return (
    <form
      onSubmit={submit}
      className="grid gap-2 rounded-lg border border-border bg-card p-3"
    >
      <div className="flex flex-wrap items-end gap-2">
        <label className="grid min-w-60 flex-1 gap-1 text-xs text-muted-foreground">
          {t('connect.tokenLabel')}
          <SecretInput
            value={token}
            disabled={!canWrite}
            spellCheck={false}
            placeholder={t('connect.tokenPlaceholder')}
            onChange={(e) => setToken(e.target.value)}
            className="h-8 text-sm"
          />
        </label>
        <Button
          type="submit"
          size="sm"
          disabled={!canWrite || !token.trim() || connect.isPending}
        >
          {connect.isPending ? t('connect.connecting') : t('connect.submit')}
        </Button>
      </div>
      <p className="text-xs text-muted-foreground">
        {t('connect.scopeHint', { scope: help.scope })}{' '}
        <a
          href={help.token_url}
          target="_blank"
          rel="noreferrer noopener"
          className="underline underline-offset-2"
        >
          {t('connect.createToken')}
        </a>
      </p>
      {connect.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {connect.error.message}
        </p>
      ) : null}
    </form>
  )
}

// ref: 2aa91c9b7ee9
