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
import { dashboardUrlQueryOptions } from '../../queries/dashboardUrl'
import {
  useIngressSettings,
  useUpdateIngressSettings,
  type IngressSettings,
} from '../../queries/domains'
import { httpsStatusQueryOptions } from '../../queries/httpsStatus'
import { PrimaryDomainField } from '../PrimaryDomainField'

const HTTPS_VARIANT = {
  issued: 'success',
  pending: 'warning',
  off: 'warning',
  failed: 'destructive',
} as const

function DashboardDomainForm({
  settings,
  onDone,
}: {
  settings: IngressSettings
  onDone: () => void
}) {
  const { t } = useTranslation('domains')
  const id = useId()
  const formId = `${id}-form`
  const update = useUpdateIngressSettings({ inlineError: true })
  const [draft, setDraft] = useState(
    settings.primary_domain?.endsWith('.sslip.io')
      ? ''
      : (settings.primary_domain ?? ''),
  )
  const [touched, setTouched] = useState(false)
  const domain = draft.trim().toLowerCase()
  const valid = isDomainName(domain)
  const invalid = touched && domain !== '' && !valid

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
              onDone()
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
  const isSet = Boolean(primary) && !primary?.endsWith('.sslip.io')
  const current =
    dashboard.data?.dashboard_url || primary || window.location.origin
  const state = https.data?.state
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
                  {primary}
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
          onDone={() => {
            setOpen(false)
          }}
        />
      </ModalShell>
    </section>
  )
}
