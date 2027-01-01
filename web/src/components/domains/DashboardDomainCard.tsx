import { LoadError } from '@/components/LoadError'
import { useId, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { CopyButton } from '@/components/ui/copy-button'
import { GlassTile } from '@/components/ui/glass-tile'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { isDomainName } from '../../lib/domainSuggestions'
import {
  dashboardUrlQueryOptions,
  needsDashboardUrlConfirm,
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
import { RailRow } from '../account/AccountCardStates'
import { hostOf, isOwnDomain } from './domainStats'
import { useDomainUrl } from '../overview/useAppUrl'

const HTTPS_VARIANT = {
  issued: 'success',
  pending: 'warning',
  off: 'warning',
  failed: 'destructive',
} as const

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
      <div className="flex items-center gap-2">
        <p className="font-mono text-sm break-all">{url}</p>
        <CopyButton value={url} />
      </div>
      <p className="mt-2 text-xs text-muted-foreground">
        {t('dashboardDomain.urlOffer')}
      </p>
      <ModalFooter
        status={
          update.isError && !needsDashboardUrlConfirm(update.error) ? (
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
  const toUrl = useDomainUrl()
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
              const url = toUrl(domain)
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

// The control plane's own domain as one rail row.
export function DashboardDomainCard({
  open: controlled,
  onOpenChange,
}: {
  /** Set both when another control on the page opens the same dialog. */
  open?: boolean
  onOpenChange?: (open: boolean) => void
} = {}) {
  const { t } = useTranslation('domains')
  const { data: settings } = useIngressSettings()
  const dashboard = useQuery(dashboardUrlQueryOptions())
  const https = useQuery(httpsStatusQueryOptions())
  const [own, setOwn] = useState(false)
  const open = controlled ?? own
  const setOpen = onOpenChange ?? setOwn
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

  if (dashboard.isError && !dashboard.data) {
    return (
      <LoadError
        error={dashboard.error}
        onRetry={() => void dashboard.refetch()}
      />
    )
  }

  return (
    <section aria-label={t('dashboardDomain.title')}>
      <Card size="sm">
        <CardContent>
          <RailRow
            icon={
              <GlassTile tone={isSet ? 'success' : 'muted'} size="sm">
                <GlobeGlassIcon />
              </GlassTile>
            }
            title={
              <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                <h2>{t('dashboardDomain.title')}</h2>
                {isSet && state ? (
                  <Badge variant={HTTPS_VARIANT[state]}>
                    {t(`dashboardDomain.https.${state}`)}
                  </Badge>
                ) : null}
                {isSet ? null : (
                  <Badge variant="muted">{t('dashboardDomain.notSet')}</Badge>
                )}
              </div>
            }
            hint={
              <span className="font-mono">{isSet ? address : current}</span>
            }
          >
            <div className="flex flex-wrap items-center gap-3 pl-11">
              <Button
                type="button"
                size="xs"
                variant="outline"
                onClick={() => {
                  setOpen(true)
                }}
              >
                {isSet ? t('dashboardDomain.change') : t('dashboardDomain.set')}
              </Button>
              {isSet && state && state !== 'issued' ? (
                <Link
                  to="/settings/platform/https"
                  className="text-xs underline underline-offset-4"
                >
                  {t('dashboardDomain.httpsSettings')}
                </Link>
              ) : null}
            </div>
          </RailRow>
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
