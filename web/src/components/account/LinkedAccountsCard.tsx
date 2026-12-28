import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  GlobeGlassIcon,
  LinkGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { formatDay } from '@/lib/dateFormat'
import { brandKeyFor, PROVIDER_NAMES } from '@/lib/oauthProviders'
import { cn } from '@/lib/utils'
import { useIsRoot } from '../../hooks/useIsRoot'
import {
  linkedAccountsQueryOptions,
  useStartProviderLink,
  type AccountApiError,
  type LinkedAccounts,
  type LinkSearch,
} from '../../queries/accountSelf'
import { BrandIcon, isBrandIconName } from '../BrandIcon'
import { StepUpDialog } from '../env/StepUpDialog'
import { CardError, CardLoading } from './AccountCardStates'
import { UnlinkProviderButton } from './UnlinkProviderButton'
import { LINKED_ACCOUNTS_STEP_UP } from '../../queries/envProtection'

const ERROR_KEYS = {
  already_linked: 'linked.errors.alreadyLinked',
  provider_denied: 'linked.errors.providerDenied',
  domain_not_allowed: 'linked.errors.domainNotAllowed',
  invalid_state: 'linked.errors.invalidState',
  recent_sign_in_required: 'linked.errors.recentSignIn',
  account_blocked: 'linked.errors.accountBlocked',
  provider_disabled: 'linked.errors.providerDisabled',
  saml_invalid: 'linked.errors.samlInvalid',
} as const

function isKnownError(code: string): code is keyof typeof ERROR_KEYS {
  return Object.hasOwn(ERROR_KEYS, code)
}

function ProviderMark({ provider }: { provider: string }) {
  const brand = brandKeyFor(provider)
  return (
    <span
      aria-hidden="true"
      className="flex size-7 shrink-0 items-center justify-center rounded-inner border border-border bg-background text-foreground"
    >
      {isBrandIconName(brand) ? (
        <BrandIcon name={brand} className="size-4" />
      ) : (
        <GlobeGlassIcon size="1.4em" />
      )}
    </span>
  )
}

function scrollToRow(el: HTMLLIElement | null) {
  el?.scrollIntoView?.({ block: 'center' })
}

function providerName(p: { provider: string; display_name?: string }) {
  return p.display_name || PROVIDER_NAMES[p.provider] || p.provider
}

/** The sign-in providers on your own account: link one, unlink one. */
export function LinkedAccountsCard({
  search,
  onResultSeen,
}: {
  search: LinkSearch
  onResultSeen: () => void
}) {
  const { t } = useTranslation('account')
  const query = useQuery(linkedAccountsQueryOptions())
  const isRoot = useIsRoot()
  const start = useStartProviderLink()
  const [proving, setProving] = useState<string | null>(null)
  // Kept after the address is cleaned, so the message outlives the query parameter.
  const [linked, setLinked] = useState(search.linked)
  const [errorCode, setErrorCode] = useState(search.link_error)

  useEffect(() => {
    if (search.linked || search.link_error) onResultSeen()
  }, [search.linked, search.link_error, onResultSeen])

  const data: LinkedAccounts | undefined = query.data
  const nameOf = (id: string) =>
    providerName(
      data?.linked.find((p) => p.provider === id) ??
        data?.available.find((p) => p.provider === id) ?? { provider: id },
    )

  const clearResult = () => {
    setLinked(undefined)
    setErrorCode(undefined)
  }
  const showError = (e: AccountApiError) => setErrorCode(e.code || 'generic')
  const startLink = (provider: string) => {
    start.mutate(provider, {
      onSuccess: (res) => window.location.assign(res.authorize_url),
      onError: showError,
    })
  }

  return (
    <Card id="linked-accounts" className="scroll-mt-24">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <LinkGlassIcon className="size-5" aria-hidden="true" />
          {t('linked.title')}
        </CardTitle>
        <CardDescription>{t('linked.description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        {linked ? (
          <Alert role="status">
            <CircleCheckGlassIcon size="1.7em" aria-hidden="true" />
            <AlertDescription>
              {t('linked.success', { provider: nameOf(linked) })}
            </AlertDescription>
          </Alert>
        ) : null}
        {errorCode ? (
          <Alert variant="destructive" role="alert">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
              aria-hidden="true"
            />
            <AlertDescription>
              {t(
                isKnownError(errorCode)
                  ? ERROR_KEYS[errorCode]
                  : 'linked.errors.generic',
              )}
            </AlertDescription>
          </Alert>
        ) : null}
        {query.isPending ? <CardLoading /> : null}
        {query.isError ? (
          <CardError
            retrying={query.isFetching}
            onRetry={() => void query.refetch()}
          />
        ) : null}
        {data && data.linked.length + data.available.length === 0 ? (
          <div className="flex flex-wrap items-center justify-between gap-2 text-sm text-muted-foreground">
            <p>{t(isRoot ? 'linked.emptyAdmin' : 'linked.empty')}</p>
            {isRoot ? (
              <Link
                to="/settings/oauth"
                className={buttonVariants({ variant: 'tinted', size: 'sm' })}
              >
                {t('linked.setUpProviders')}
              </Link>
            ) : null}
          </div>
        ) : null}
        {data && data.linked.length + data.available.length > 0 ? (
          <ul className="divide-y divide-border text-sm">
            {data.linked.map((p) => (
              <li
                key={p.provider}
                className="flex flex-wrap items-center gap-3 py-2"
              >
                <ProviderMark provider={p.provider} />
                <div className="min-w-0 flex-1 basis-40">
                  <p className="flex flex-wrap items-center gap-2 font-medium break-words">
                    {providerName(p)}
                    {p.provider_enabled ? null : (
                      <Badge variant="muted">{t('linked.turnedOff')}</Badge>
                    )}
                  </p>
                  <p className="text-xs wrap-anywhere text-muted-foreground">
                    {p.account_label ? `${p.account_label} · ` : ''}
                    {t('linked.since', { date: formatDay(p.linked_at) })}
                  </p>
                </div>
                <UnlinkProviderButton
                  provider={p.provider}
                  label={providerName(p)}
                  canUnlink={p.can_unlink}
                  blockedReason={p.blocked_reason}
                  proof={data.proof}
                  onError={showError}
                />
              </li>
            ))}
            {data.available.map((p) => (
              <li
                key={p.provider}
                // ?link= only points at the row: starting it takes a click.
                ref={search.link === p.provider ? scrollToRow : undefined}
                className={cn(
                  'flex items-center gap-3 py-2',
                  search.link === p.provider &&
                    'rounded-lg bg-foreground/5 px-2',
                )}
              >
                <ProviderMark provider={p.provider} />
                <span className="min-w-0 flex-1 font-medium break-words">
                  {providerName(p)}
                </span>
                <Button
                  type="button"
                  size="sm"
                  variant="tinted"
                  disabled={start.isPending}
                  aria-label={t('linked.linkLabel', {
                    provider: providerName(p),
                  })}
                  onClick={() => {
                    clearResult()
                    if (data.proof === 'step_up') setProving(p.provider)
                    else startLink(p.provider)
                  }}
                >
                  {t('linked.link')}
                </Button>
              </li>
            ))}
          </ul>
        ) : null}
        <StepUpDialog
          scope={proving ? LINKED_ACCOUNTS_STEP_UP : null}
          description={t('linked.stepUpLink', {
            provider: proving ? nameOf(proving) : '',
          })}
          onVerified={() => {
            if (proving) startLink(proving)
            setProving(null)
          }}
          onCancel={() => setProving(null)}
        />
      </CardContent>
    </Card>
  )
}

// ref: 4fbfefeb27e3
