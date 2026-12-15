import { useState, type FormEvent } from 'react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { SecretInput } from '@/components/ui/secret-input'
import { useConnectAws, type AwsStatus } from '@/queries/awsHub'
import { useAwsT } from './awsFormat'

// Keys live only in these inputs and are cleared the moment the server answers.
export function ConnectCard({
  help,
  canWrite,
}: Readonly<{ help: AwsStatus['help']; canWrite: boolean }>) {
  const t = useAwsT()
  const connect = useConnectAws()
  const [region, setRegion] = useState('')
  const [keyId, setKeyId] = useState('')
  const [secret, setSecret] = useState('')
  const [roleArn, setRoleArn] = useState('')
  const ready =
    region.trim() !== '' && (keyId.trim() === '') === (secret === '')

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!ready) return
    connect.mutate(
      {
        region: region.trim(),
        access_key_id: keyId.trim() || undefined,
        secret_access_key: secret || undefined,
        role_arn: roleArn.trim() || undefined,
      },
      {
        onSettled: () => {
          setKeyId('')
          setSecret('')
        },
      },
    )
  }

  return (
    <form
      onSubmit={submit}
      className="grid gap-2 rounded-lg border border-border bg-card p-3"
    >
      <div className="grid gap-2 sm:grid-cols-2">
        <label className="grid gap-1 text-xs text-muted-foreground">
          {t('connect.region')}
          <Input
            value={region}
            disabled={!canWrite}
            spellCheck={false}
            placeholder={t('connect.regionPlaceholder')}
            onChange={(e) => setRegion(e.target.value)}
            className="h-8 text-sm"
          />
        </label>
        <label className="grid gap-1 text-xs text-muted-foreground">
          {t('connect.roleArn')}
          <Input
            value={roleArn}
            disabled={!canWrite}
            spellCheck={false}
            placeholder={t('connect.roleArnPlaceholder')}
            onChange={(e) => setRoleArn(e.target.value)}
            className="h-8 text-sm"
          />
        </label>
        <label className="grid gap-1 text-xs text-muted-foreground">
          {t('connect.keyId')}
          <Input
            value={keyId}
            disabled={!canWrite}
            spellCheck={false}
            autoComplete="off"
            onChange={(e) => setKeyId(e.target.value)}
            className="h-8 text-sm"
          />
        </label>
        <label className="grid gap-1 text-xs text-muted-foreground">
          {t('connect.secret')}
          <SecretInput
            value={secret}
            disabled={!canWrite}
            spellCheck={false}
            onChange={(e) => setSecret(e.target.value)}
            className="h-8 text-sm"
          />
        </label>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="submit"
          size="sm"
          disabled={!canWrite || !ready || connect.isPending}
        >
          {connect.isPending ? t('connect.connecting') : t('connect.submit')}
        </Button>
        <p className="text-xs text-muted-foreground">
          {t('connect.scopeHint', { scope: help.scope })}{' '}
          <a
            href={help.token_url}
            target="_blank"
            rel="noreferrer noopener"
            className="underline underline-offset-2"
          >
            {t('connect.createKey')}
          </a>
        </p>
      </div>
      {connect.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {connect.error.message}
        </p>
      ) : null}
    </form>
  )
}

// ref: f766b4007f74
