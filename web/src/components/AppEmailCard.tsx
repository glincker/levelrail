import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '../hooks/useIsRoot'
import { DisconnectConnectionDialog } from './ConnectionCard'
import { LoadError } from './LoadError'
import { ProviderMark } from './email/ProviderMark'
import { providerById, SMTP_PRESETS } from './email/emailProviders'
import {
  useAppEmail,
  useAttachAppEmail,
  useDetachAppEmail,
  useTestAppEmail,
  type AppEmail,
} from '../queries/appEmail'
import {
  emailProvidersQueryOptions,
  type EmailProvider,
} from '../queries/emailProviders'

function Mark({ provider }: Readonly<{ provider: EmailProvider }>) {
  const preset = SMTP_PRESETS.find((p) => p.host === provider.smtp_host)
  const logoId =
    provider.backend === 'smtp'
      ? preset?.logoId
      : providerById(provider.backend)?.logoId
  return (
    <ProviderMark
      logoId={logoId}
      label={provider.name || provider.backend}
      generic={provider.backend === 'smtp'}
    />
  )
}

function Attached({
  appName,
  email,
  provider,
  canManage,
}: Readonly<{
  appName: string
  email: AppEmail
  provider?: EmailProvider
  canManage: boolean
}>) {
  const { t } = useTranslation('appEmail')
  const [confirmOpen, setConfirmOpen] = useState(false)
  const [to, setTo] = useState('')
  const detach = useDetachAppEmail(appName)
  const test = useTestAppEmail(appName)
  const name = email.provider_name || email.provider_id || ''

  function handleDetach() {
    setConfirmOpen(false)
    detach.mutate(undefined, {
      onSuccess: () => toast.add({ title: t('detached'), type: 'success' }),
      onError: (error) =>
        toast.add({
          title: t('detachFailed'),
          description: error.message,
          type: 'error',
        }),
    })
  }

  function handleTest() {
    test.mutate(to.trim(), {
      onSuccess: (result) =>
        toast.add({
          title: t('testSent', { to: result.to }),
          type: 'success',
        }),
      onError: (error) =>
        toast.add({
          title: t('testFailed'),
          description: error.message,
          type: 'error',
        }),
    })
  }

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-start justify-between gap-4 rounded-lg border border-border p-3">
        <div className="flex items-start gap-2">
          {provider ? <Mark provider={provider} /> : null}
          <div className="space-y-1">
            <p className="break-all text-sm font-medium text-foreground">
              {name}
              {email.from ? ` (${email.from})` : ''}
            </p>
            <code className="block break-all font-mono text-sm text-muted-foreground">
              {email.env_vars.join(', ')}
            </code>
          </div>
        </div>
        {canManage ? (
          <DisconnectConnectionDialog
            open={confirmOpen}
            onOpenChange={setConfirmOpen}
            title={t('detachTitle')}
            description={t('detachDescription', { provider: name })}
            pending={detach.isPending}
            actionLabel={t('detach')}
            pendingLabel={t('detaching')}
            onConfirm={handleDetach}
          />
        ) : null}
      </div>
      {email.overrides_shared?.length ? (
        <p className="text-sm text-muted-foreground">
          {t('overrides', { vars: email.overrides_shared.join(', ') })}
        </p>
      ) : null}
      {canManage ? (
        <div className="flex flex-wrap items-center gap-2">
          <Input
            type="email"
            className="min-w-48 flex-1"
            value={to}
            onChange={(e) => setTo(e.target.value)}
            placeholder={t('testTo')}
            aria-label={t('testTo')}
          />
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={test.isPending}
            onClick={handleTest}
          >
            {test.isPending ? t('testSending') : t('test')}
          </Button>
        </div>
      ) : (
        <p className="text-sm text-muted-foreground">{t('rootOnly')}</p>
      )}
    </div>
  )
}

function AttachForm({
  appName,
  providers,
}: Readonly<{ appName: string; providers: EmailProvider[] }>) {
  const { t } = useTranslation('appEmail')
  const [selected, setSelected] = useState('')
  const [from, setFrom] = useState('')
  const attach = useAttachAppEmail(appName)
  const chosen = providers.find((p) => p.id === selected)

  function handleAttach() {
    attach.mutate(
      { providerId: selected, from: from.trim() || undefined },
      {
        onSuccess: (result) =>
          toast.add({
            title: t('attached'),
            description: t('attachedDescription', {
              vars: result.env_vars.join(', '),
            }),
            type: 'success',
          }),
        onError: (error) =>
          toast.add({
            title: t('attachFailed'),
            description: error.message,
            type: 'error',
          }),
      },
    )
  }

  return (
    <Field>
      <FieldLabel htmlFor="app-email-select">{t('attachLabel')}</FieldLabel>
      <div className="flex flex-wrap items-center gap-2">
        {chosen ? <Mark provider={chosen} /> : null}
        <Select
          value={selected}
          onValueChange={(value) => {
            if (value) setSelected(value)
          }}
        >
          <SelectTrigger id="app-email-select" className="min-w-48 flex-1">
            <SelectValue placeholder={t('choose')}>
              {chosen?.name || chosen?.backend}
            </SelectValue>
          </SelectTrigger>
          <SelectContent>
            {providers.map((p) => (
              <SelectItem key={p.id} value={p.id ?? ''}>
                <Mark provider={p} />
                {p.name || p.backend}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Input
          type="email"
          className="w-56"
          value={from}
          onChange={(e) => setFrom(e.target.value)}
          placeholder={t('from')}
          aria-label={t('from')}
        />
        <Button
          type="button"
          size="sm"
          disabled={attach.isPending || !selected}
          onClick={handleAttach}
        >
          {attach.isPending ? t('attaching') : t('attach')}
        </Button>
      </div>
      <FieldDescription>{t('hint')}</FieldDescription>
    </Field>
  )
}

export function AppEmailCard({ appName }: Readonly<{ appName: string }>) {
  const { t } = useTranslation('appEmail')
  const emailQuery = useAppEmail(appName)
  const providersQuery = useQuery(emailProvidersQueryOptions())
  const canManage = useIsRoot()
  const email = emailQuery.data
  const providers = providersQuery.data ?? []
  // A Mailgun API key cannot speak SMTP, the server refuses it.
  const usable = providers.filter((p) => p.backend !== 'mailgun')

  let body = null
  if (emailQuery.isError) {
    body = (
      <LoadError
        error={emailQuery.error}
        onRetry={() => void emailQuery.refetch()}
      />
    )
  } else if (email?.attached) {
    body = (
      <Attached
        appName={appName}
        email={email}
        provider={providers.find((p) => p.id === email.provider_id)}
        canManage={canManage}
      />
    )
  } else if (email && !canManage) {
    body = (
      <>
        <p className="text-sm text-muted-foreground">{t('empty')}</p>
        <p className="text-sm text-muted-foreground">{t('rootOnly')}</p>
      </>
    )
  } else if (providersQuery.isError) {
    body = <p className="text-sm text-muted-foreground">{t('noAccess')}</p>
  } else if (email) {
    body = (
      <>
        <p className="text-sm text-muted-foreground">{t('empty')}</p>
        {usable.length > 0 ? (
          <AttachForm appName={appName} providers={usable} />
        ) : null}
        <Link to="/settings/email" className="text-sm underline">
          {t('connect')}
        </Link>
      </>
    )
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">{body}</CardContent>
    </Card>
  )
}

// ref: d8b0be1f2d0b
