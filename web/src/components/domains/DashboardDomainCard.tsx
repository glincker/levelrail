import { useId, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { isDomainName } from '../../lib/domainSuggestions'
import {
  dashboardUrlQueryOptions,
  isPasskeyResetConflict,
  useUpdateDashboardUrl,
} from '../../queries/dashboardUrl'
import {
  useIngressSettings,
  useUpdateIngressSettings,
  type IngressSettings,
} from '../../queries/domains'
import { httpsStatusQueryOptions } from '../../queries/httpsStatus'
import { PasskeyResetConfirm } from '../passkeys/PasskeyResetConfirm'
import { PrimaryDomainField } from '../PrimaryDomainField'

const HTTPS_VARIANT = {
  issued: 'success',
  pending: 'warning',
  off: 'warning',
  failed: 'destructive',
} as const

// A generated sslip.io name is a fallback, not a domain the operator set.
function isOwnDomain(name: string | undefined): boolean {
  return Boolean(name) && !name?.endsWith('.sslip.io')
}

function hostOf(url: string): string {
  return URL.canParse(url) ? new URL(url).hostname : ''
}

// Second step: passkeys and links follow the dashboard URL, not the domain.
function UseAsDashboardUrl({
  url,
  onDone,
}: {
  url: string
  onDone: () => void
}) {
  const { t } = useTranslation('domains')
  const update = useUpdateDashboardUrl()
  const saved = () => {
    toast.add({ title: t('dashboardDomain.urlSaved'), type: 'success' })
    onDone()
  }
  return (
    <>
      <p className="font-mono text-sm break-all">{url}</p>
      <p className="mt-2 text-xs text-muted-foreground">
        {t('dashboardDomain.urlOffer')}
      </p>
      <ModalFooter
        status={
          update.isError && !isPasskeyResetConflict(update.error) ? (
            <span role="alert" className="text-sm text-destructive">
              {update.error.message}
            </span>
          ) : null
        }
      >
        <Button type="button" variant="outline" onClick={onDone}>
          {t('dashboardDomain.urlSkip')}
        </Button>
        <Button
          type="button"
          disabled={update.isPending}
          onClick={() => {
            update.mutate({ dashboard_url: url }, { onSuccess: saved })
          }}
        >
          {t('dashboardDomain.urlUse')}
        </Button>
      </ModalFooter>
      <PasskeyResetConfirm update={update} onSaved={saved} />
    </>
  )
}

function DashboardDomainForm({
  settings,
  dashboardUrl,
  onDone,
}: {
  settings: IngressSettings
  dashboardUrl: string
  onDone: () => void
}) {
  const { t } = useTranslation('domains')
  const id = useId()
  const formId = `${id}-form`
  const update = useUpdateIngressSettings({ inlineError: true })
  const [draft, setDraft] = useState(() => {
    const known = [settings.primary_domain, hostOf(dashboardUrl)]
    return known.find(isOwnDomain) ?? ''
  })
  const [offerUrl, setOfferUrl] = useState('')
  const [touched, setTouched] = useState(false)
  const domain = draft.trim().toLowerCase()
  const valid = isDomainName(domain)
  const invalid = touched && domain !== '' && !valid

  if (offerUrl) return <UseAsDashboardUrl url={offerUrl} onDone={onDone} />

  return (
    <form
      id={formId}
      noValidate
      onSubmit={(e) => {
        e.preventDefault()
        setTouched(true)
        if (!valid) return
        update.mutate(
          { ...settings, primary_domain: domain },
          {
            onSuccess: () => {
              toast.add({
                title: t('dashboardDomain.saved'),
                type: 'success',
              })
              const url = `https://${domain}`
              if (url === dashboardUrl.toLowerCase()) onDone()
              else setOfferUrl(url)
            },
          },
        )
      }}
    >
      <Field>
        <FieldLabel htmlFor={id}>{t('dashboardDomain.field')}</FieldLabel>
        <PrimaryDomainField
          id={id}
          value={draft}
          onChange={setDraft}
          onBlur={() => {
            setTouched(true)
          }}
          settings={settings}
          invalid={invalid}
        />
        {invalid ? (
          <FieldError>{t('dashboardDomain.invalid')}</FieldError>
        ) : null}
      </Field>
      <p className="mt-3 text-xs text-muted-foreground">
        {t('dashboardDomain.needs')}
      </p>
      <ModalFooter
        status={
          update.isError ? (
            <span role="alert" className="text-sm text-destructive">
              {update.error.message}
            </span>
          ) : null
        }
      >
        <Button type="button" variant="outline" onClick={onDone}>
          {t('dashboardDomain.cancel')}
        </Button>
        <Button
          type="submit"
          form={formId}
          disabled={!valid || update.isPending}
        >
          {update.isPending
            ? t('dashboardDomain.saving')
            : t('dashboardDomain.save')}
        </Button>
      </ModalFooter>
    </form>
  )
}

// The control plane's own domain: a setup card until set, then one row.
export function DashboardDomainCard() {
  const { t } = useTranslation('domains')
  const { data: settings } = useIngressSettings()
  const dashboard = useQuery(dashboardUrlQueryOptions())
  const https = useQuery(httpsStatusQueryOptions())
  const [open, setOpen] = useState(false)
  const primary = settings.primary_domain
  const dashboardUrl = dashboard.data?.dashboard_url ?? ''
  // The tunnel flow saves only dashboard_url, so either one counts as set.
  const urlSet = isOwnDomain(hostOf(dashboardUrl))
  const isSet = urlSet || isOwnDomain(primary)
  const address = urlSet ? dashboardUrl : primary
  const current = dashboardUrl || primary || window.location.origin
  // HTTPS status describes the primary domain only.
  const state =
    urlSet && hostOf(dashboardUrl) !== primary ? undefined : https.data?.state
  const httpsBadge = state ? (
    <Badge variant={HTTPS_VARIANT[state]}>
      {t(`dashboardDomain.https.${state}`)}
    </Badge>
  ) : null

  return (
    <section aria-label={t('dashboardDomain.title')}>
      <Card className={isSet ? 'p-0' : 'border-tone-warning-border p-0'}>
        <CardContent className="flex flex-wrap items-center gap-x-4 gap-y-3 p-4">
          <GlobeGlassIcon className="size-6 shrink-0" aria-hidden="true" />
          {isSet ? (
            <>
              <div className="flex min-w-0 flex-1 flex-wrap items-center gap-2">
                <h2 className="text-sm text-muted-foreground">
                  {t('dashboardDomain.title')}
                </h2>
                <span className="font-mono text-sm font-medium break-all">
                  {address}
                </span>
                {httpsBadge}
              </div>
              {state && state !== 'issued' ? (
                <Link
                  to="/settings/platform/https"
                  className="text-sm underline underline-offset-4"
                >
                  {t('dashboardDomain.httpsSettings')}
                </Link>
              ) : null}
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => {
                  setOpen(true)
                }}
              >
                {t('dashboardDomain.change')}
              </Button>
            </>
          ) : (
            <>
              <div className="min-w-48 flex-1 space-y-1">
                <div className="flex flex-wrap items-center gap-2">
                  <h2 className="text-sm font-semibold">
                    {t('dashboardDomain.title')}
                  </h2>
                  <Badge variant="warning">{t('dashboardDomain.notSet')}</Badge>
                  {httpsBadge}
                </div>
                <p className="text-sm">
                  <span className="text-muted-foreground">
                    {t('dashboardDomain.current')}{' '}
                  </span>
                  <span className="font-mono break-all">{current}</span>
                </p>
                <p className="text-xs text-muted-foreground">
                  {t('dashboardDomain.needs')}
                </p>
              </div>
              <Button
                type="button"
                size="sm"
                className="w-full sm:w-auto"
                onClick={() => {
                  setOpen(true)
                }}
              >
                {t('dashboardDomain.set')}
              </Button>
            </>
          )}
        </CardContent>
      </Card>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="md"
        title={t('dashboardDomain.set')}
        subtitle={t('dashboardDomain.about')}
      >
        <DashboardDomainForm
          settings={settings}
          dashboardUrl={dashboardUrl}
          onDone={() => {
            setOpen(false)
          }}
        />
      </ModalShell>
    </section>
  )
}
