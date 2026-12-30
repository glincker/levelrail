import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { LockGlassIcon, LockOpenGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Skeleton } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'
import {
  useClearDomainClientCert,
  useDomainClientCert,
  useSetDomainClientCert,
} from '../queries/domainClientCert'
import { LoadError } from './LoadError'
import { SettingSummary } from './domains/SettingSummary'

export function DomainClientCertControl({
  appName,
  domain,
}: {
  appName: string
  domain: string
}) {
  const { t } = useTranslation('domains')
  const { data, isLoading, error, refetch } = useDomainClientCert(
    appName,
    domain,
  )
  const save = useSetDomainClientCert(appName, domain)
  const clear = useClearDomainClientCert(appName, domain)
  const [open, setOpen] = useState(false)
  const [pem, setPem] = useState('')
  const [hasKey, setHasKey] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const [confirmingSave, setConfirmingSave] = useState(false)

  if (isLoading) {
    return <Skeleton className="h-7 w-32" aria-hidden="true" />
  }
  if (!data && error) {
    return <LoadError error={error} onRetry={() => void refetch()} />
  }

  const required = data?.required ?? false
  const pending = save.isPending || clear.isPending

  return (
    <SettingSummary
      status={
        required ? (
          <Badge
            variant={data?.refused ? 'destructive' : 'success'}
            className="shrink-0"
          >
            <LockGlassIcon className="size-4.5" />
            {data?.refused ? t('clientCert.refused') : t('clientCert.on')}
          </Badge>
        ) : (
          <Badge variant="muted" className="shrink-0">
            <LockOpenGlassIcon className="size-4.5" />
            {t('clientCert.off')}
          </Badge>
        )
      }
      summary={data?.ca_subjects?.join(', ') || undefined}
      editLabel={required ? t('clientCert.manage') : t('clientCert.add')}
      closeLabel={t('clientCert.close')}
      editing={open}
      onEditingChange={setOpen}
    >
      <form
        className="mt-3 space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          // A private key must never be sent to the server.
          const leaked = pem.includes('PRIVATE KEY')
          setHasKey(leaked)
          if (leaked || !pem.trim()) return
          save.reset()
          setConfirmingSave(true)
        }}
      >
        <Field>
          <FieldLabel htmlFor={`client-ca-${domain}`}>
            {t('clientCert.caLabel')}
          </FieldLabel>
          <Textarea
            id={`client-ca-${domain}`}
            rows={6}
            spellCheck={false}
            autoComplete="off"
            className="font-mono text-xs"
            placeholder="-----BEGIN CERTIFICATE-----"
            value={pem}
            onChange={(e) => setPem(e.target.value)}
            disabled={pending}
          />
          <FieldDescription>{t('clientCert.help')}</FieldDescription>
        </Field>
        {hasKey ? (
          <Alert variant="destructive">
            <AlertDescription>{t('clientCert.keyPasted')}</AlertDescription>
          </Alert>
        ) : null}
        {data?.pending ? (
          <Alert>
            <AlertDescription>{t('clientCert.pending')}</AlertDescription>
          </Alert>
        ) : null}
        <div className="flex items-center gap-2">
          <Button type="submit" size="sm" disabled={pending || !pem.trim()}>
            {save.isPending ? t('clientCert.saving') : t('clientCert.save')}
          </Button>
          {required ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={pending}
              onClick={() => setConfirming(true)}
            >
              {t('clientCert.remove')}
            </Button>
          ) : null}
        </div>
      </form>
      <ConfirmDialog
        open={confirmingSave}
        onOpenChange={setConfirmingSave}
        title={t('clientCert.confirmTitle', { domain })}
        description={t('clientCert.confirmBody')}
        confirmLabel={t('clientCert.save')}
        pending={save.isPending}
        error={save.error?.message}
        onConfirm={() => {
          save.mutate(pem, {
            onSuccess: () => {
              setPem('')
              setConfirmingSave(false)
            },
          })
        }}
      />
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('clientCert.removeTitle', { domain })}
        description={t('clientCert.removeBody', { domain })}
        confirmLabel={t('clientCert.remove')}
        tone="destructive"
        pending={clear.isPending}
        error={clear.error?.message}
        onConfirm={() => {
          clear.mutate(undefined, { onSuccess: () => setConfirming(false) })
        }}
      />
    </SettingSummary>
  )
}

// ref: a5ba812051dc
