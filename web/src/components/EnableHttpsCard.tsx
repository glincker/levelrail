import { BriefText } from '@/components/ui/brief-text'
import { useEffect, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import {
  CircleCheckGlassIcon,
  LockGlassIcon,
  MailGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import {
  httpsStatusKey,
  httpsStatusQueryOptions,
  useEnableHttps,
} from '../queries/httpsStatus'
import { HttpsPreflightLights } from './HttpsPreflightLights'
import type { HttpsStatus } from '../queries/httpsStatus'
import {
  needsDashboardUrlConfirm,
  useUpdateDashboardUrl,
} from '../queries/dashboardUrl'
import { PasskeyResetConfirm } from './passkeys/PasskeyResetConfirm'
import { libraryCertForHost, ownCertsQueryOptions } from '../queries/tlsLibrary'
import {
  useServerAddress,
  useSetServerAddress,
  type ServerAddress,
} from '../queries/serverAddress'
import { useAuthUsername } from '../hooks/useAuthUsername'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button, buttonVariants } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { AuthInput } from './auth/AuthInput'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { toast } from '@/components/ui/toast'
import { formatDate } from '@/lib/formatDate'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import { useDomainUrl } from './overview/useAppUrl'

const HTTPS_SCHEME = 'https:'

function useAutoSaveDashboardUrl(
  status: HttpsStatus | undefined,
  enabled: boolean,
) {
  const update = useUpdateDashboardUrl()
  const done = useRef(false)
  const { t } = useTranslation('https')
  const toUrl = useDomainUrl()
  useEffect(() => {
    if (!enabled || done.current) return
    if (!status || status.state !== 'issued' || status.staging) return
    const target = toUrl(status.domain ?? '')
    // Saved only from a tab already on that https URL, so it is proven to
    // work before sign-in over plain HTTP gets refused.
    if (window.location.protocol !== HTTPS_SCHEME) return
    if (window.location.host !== new URL(target).host) return
    if (status.dashboard_url === target) return
    done.current = true
    update.mutate(
      { dashboard_url: target },
      {
        onSuccess: () =>
          toast.add({
            title: t('card.dashboardUrlSaved', { url: target }),
            type: 'success',
          }),
        onError: (error) => {
          if (needsDashboardUrlConfirm(error)) return
          toast.add({ title: t('card.dashboardUrlFailed'), type: 'error' })
        },
      },
    )
  }, [enabled, status, update, t, toUrl])
  return update
}

function EnableForm({
  suggestedDomain,
  initialEmail,
  pending,
  error,
  onSubmit,
}: {
  suggestedDomain: string
  initialEmail: string
  pending: boolean
  error?: string
  onSubmit: (email: string, staging: boolean) => void
}) {
  const { t } = useTranslation('https')
  const [email, setEmail] = useState(initialEmail)
  const [staging, setStaging] = useState(false)
  function submit(e: FormEvent) {
    e.preventDefault()
    onSubmit(email.trim(), staging)
  }
  return (
    <form onSubmit={submit} className="space-y-4">
      <p className="max-w-prose text-sm text-muted-foreground">
        {t('card.description', { domain: suggestedDomain })}
      </p>
      <p className="max-w-prose text-sm text-muted-foreground">
        {t('card.httpSignInNote')}
      </p>
      <div className="max-w-sm space-y-1.5">
        <Label htmlFor="enable-https-email">{t('card.emailLabel')}</Label>
        <AuthInput
          id="enable-https-email"
          icon={MailGlassIcon}
          type="email"
          autoComplete="email"
          placeholder="you@yourdomain.com"
          value={email}
          onChange={(e) => setEmail(e.target.value)}
          required
        />
        <BriefText text={t('card.emailHelp')} className="text-xs" />
      </div>
      <div className="flex items-start gap-2">
        <Checkbox
          id="enable-https-staging"
          checked={staging}
          onCheckedChange={(v) => setStaging(v === true)}
        />
        <div className="space-y-0.5">
          <Label htmlFor="enable-https-staging">{t('card.stagingLabel')}</Label>
          <BriefText text={t('card.stagingHelp')} className="text-xs" />
        </div>
      </div>
      {error ? <p className="text-xs text-destructive">{error}</p> : null}
      <Button type="submit" disabled={pending || email.trim() === ''}>
        {pending ? t('card.enabling') : t('card.enable')}
      </Button>
    </form>
  )
}

/** PublicAddressForm saves the address the free name is made from; the server uses it at once, without a restart. */
function PublicAddressForm({ address }: { address?: ServerAddress }) {
  const { t } = useTranslation('https')
  const queryClient = useQueryClient()
  const save = useSetServerAddress()
  const [typed, setTyped] = useState<string>()
  const value = typed ?? address?.ipv4 ?? address?.ipv6 ?? ''
  const ip = value.trim()
  return (
    <form
      className="space-y-1.5"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate(
          // Saving one family must not drop the other one someone set by hand.
          { ...address?.override, [ip.includes(':') ? 'ipv6' : 'ipv4']: ip },
          {
            onSuccess: () => {
              void queryClient.invalidateQueries({ queryKey: httpsStatusKey })
            },
          },
        )
      }}
    >
      <Label htmlFor="https-public-ip">{t('card.publicIp')}</Label>
      <div className="flex max-w-sm gap-2">
        <Input
          id="https-public-ip"
          value={value}
          placeholder="203.0.113.10"
          autoComplete="off"
          spellCheck={false}
          className="min-w-0 flex-1 font-mono"
          onChange={(e) => {
            save.reset()
            setTyped(e.target.value)
          }}
        />
        <Button type="submit" disabled={ip === '' || save.isPending}>
          {t('card.useAddress')}
        </Button>
      </div>
      <p role="status" className="text-sm text-muted-foreground">
        {save.isError ? (
          <span className="text-destructive">{save.error.message}</span>
        ) : save.isSuccess ? (
          // Still here after saving: no free name can be made from it.
          t('card.addressNotPublic')
        ) : null}
      </p>
    </form>
  )
}

function StatusBody({
  status,
  onRetry,
  onRecheck,
  rechecking,
  openLink,
}: {
  status: HttpsStatus
  onRetry: () => void
  onRecheck: () => void
  rechecking: boolean
  openLink: boolean
}) {
  const { t } = useTranslation('https')
  const toUrl = useDomainUrl()
  const library = libraryCertForHost(
    useQuery(ownCertsQueryOptions()).data?.items,
    status.domain,
  )
  if (status.state === 'pending') {
    return (
      <div className="space-y-3">
        <p className="flex items-center gap-2 text-sm" role="status">
          <LevelrailLoader size="row" decorative />
          {t('card.pending', { domain: status.domain })}
        </p>
        <HttpsPreflightLights />
      </div>
    )
  }
  if (status.state === 'issued') {
    const date = status.not_after ? formatDate(new Date(status.not_after)) : ''
    return (
      <div className="space-y-3">
        <p className="flex items-center gap-2 text-sm font-medium">
          <CircleCheckGlassIcon className="size-5 text-tone-success" />
          {t('card.issued', { domain: status.domain })}
        </p>
        <p className="text-xs text-muted-foreground">
          {library
            ? t('card.issuedDetailOwn', {
                issuer: status.issuer,
                date,
                name: library.name,
              })
            : t('card.issuedDetail', { issuer: status.issuer, date })}
        </p>
        {status.staging ? (
          <Alert>
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>{t('card.stagingIssued')}</AlertDescription>
          </Alert>
        ) : openLink ? (
          <a
            href={toUrl(status.domain ?? '')}
            rel="noreferrer"
            className={buttonVariants()}
          >
            {t('card.openDashboard')}
          </a>
        ) : null}
      </div>
    )
  }
  return (
    <div className="space-y-3">
      <Alert variant="destructive">
        <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
        <AlertTitle>{t('card.failedTitle')}</AlertTitle>
        <AlertDescription>
          <p>{t(`hint.${status.hint ?? 'unknown'}`)}</p>
          {status.error ? (
            <p className="mt-1 font-mono text-xs break-words">{status.error}</p>
          ) : null}
        </AlertDescription>
      </Alert>
      <HttpsPreflightLights hint={status.hint} />
      <p className="text-xs text-muted-foreground">{t('card.recheckHelp')}</p>
      <div className="flex flex-wrap gap-2">
        <Button type="button" onClick={onRecheck} disabled={rechecking}>
          {rechecking ? t('card.rechecking') : t('card.recheck')}
        </Button>
        <Button type="button" variant="outline" onClick={onRetry}>
          {t('card.retry')}
        </Button>
      </div>
    </div>
  )
}

/** EnableHttpsCard is the one-click zero-DNS HTTPS flow for the dashboard. */
export function EnableHttpsCard({
  compact = false,
  openLink = true,
}: {
  compact?: boolean
  /** Off where the page has its own way to the new address and asks before saving it. */
  openLink?: boolean
}) {
  const { t } = useTranslation('https')
  const queryClient = useQueryClient()
  const [expanded, setExpanded] = useState(false)
  const {
    data: status,
    refetch,
    isFetching,
  } = useQuery(httpsStatusQueryOptions())
  const enable = useEnableHttps()
  const username = useAuthUsername()
  const address = useServerAddress()
  const behindNat = address.data?.behind_nat === true
  const [retrying, setRetrying] = useState(false)
  const saveUrl = useAutoSaveDashboardUrl(status, openLink)

  const showForm = status?.state === 'off' || retrying
  const initialEmail =
    status?.default_email ?? (username?.includes('@') ? username : '')
  if (
    compact &&
    !expanded &&
    status?.state === 'off' &&
    status.suggested_domain &&
    !retrying
  ) {
    return (
      <Card>
        <CardContent className="grid grid-cols-[1fr_auto] items-center gap-x-2 gap-y-0.5">
          <p className="flex min-w-0 items-center gap-2 text-sm font-medium">
            <LockGlassIcon aria-hidden="true" className="size-5 shrink-0" />
            <TruncatedText
              as="span"
              text={t('card.title')}
              className="truncate"
            />
          </p>
          <Button
            type="button"
            size="sm"
            aria-expanded={false}
            onClick={() => setExpanded(true)}
          >
            {t('card.setUp')}
          </Button>
          <p className="col-span-2 text-xs text-muted-foreground sm:col-span-1 sm:col-start-1">
            {t('card.compactHint')}
          </p>
        </CardContent>
      </Card>
    )
  }
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <LockGlassIcon className="size-5" />
          {t('card.title')}
        </CardTitle>
        {status?.state === 'off' && !status.suggested_domain ? (
          <CardDescription>{t('card.needsAddress')}</CardDescription>
        ) : null}
      </CardHeader>
      <CardContent>
        {status?.state === 'off' && !status.suggested_domain ? (
          <PublicAddressForm address={address.data} />
        ) : null}
        {showForm && status?.suggested_domain && behindNat ? (
          <p className="mb-4 text-xs text-muted-foreground">
            {t('card.natNote')}{' '}
            <Link to="/settings/cloudflare-tunnel" className="underline">
              {t('card.openTunnel')}
            </Link>
          </p>
        ) : null}
        {status && showForm && status.suggested_domain ? (
          <div className="mb-4">
            <HttpsPreflightLights />
          </div>
        ) : null}
        {status && showForm && status.suggested_domain ? (
          <EnableForm
            suggestedDomain={status.suggested_domain}
            initialEmail={initialEmail}
            pending={enable.isPending}
            error={enable.error?.message}
            onSubmit={(email, staging) =>
              enable.mutate(
                { email, staging },
                { onSuccess: () => setRetrying(false) },
              )
            }
          />
        ) : null}
        {status && !showForm && status.state !== 'off' ? (
          <StatusBody
            status={status}
            onRetry={() => setRetrying(true)}
            onRecheck={() => {
              void refetch()
              void queryClient.invalidateQueries({ queryKey: httpsStatusKey })
            }}
            rechecking={isFetching}
            openLink={openLink}
          />
        ) : null}
        <PasskeyResetConfirm update={saveUrl} />
      </CardContent>
    </Card>
  )
}
