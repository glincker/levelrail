import { LoadError } from '@/components/LoadError'
import { useId, useState, type FormEvent } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon, MailGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { appsDomainFrom, dashboardNameFor } from '../../lib/appsDomain'
import {
  ingressSettingsQueryOptions,
  useUpdateIngressSettings,
} from '../../queries/domains'
import {
  httpsStatusKey,
  httpsStatusQueryOptions,
} from '../../queries/httpsStatus'
import { AuthInput } from '../auth/AuthInput'
import { isOwnDomain } from '../domains/domainStats'

/** DashboardAddressField gives the dashboard a name of its own; the server then asks for its certificate. */
export function DashboardAddressField() {
  const { t } = useTranslation('onboarding')
  const id = useId()
  const qc = useQueryClient()
  const ingress = useQuery(ingressSettingsQueryOptions())
  const settings = ingress.data
  const { data: https } = useQuery({
    ...httpsStatusQueryOptions(),
    retry: false,
  })
  const update = useUpdateIngressSettings({ inlineError: true })
  const [typed, setTyped] = useState<string>()
  const [typedEmail, setTypedEmail] = useState('')
  if (ingress.isError && !settings) {
    return (
      <LoadError error={ingress.error} onRetry={() => void ingress.refetch()} />
    )
  }
  if (!settings) return null

  const current = settings.primary_domain ?? ''
  const saved = isOwnDomain(current) ? current : ''
  const value =
    typed ?? (saved || dashboardNameFor(settings.apps_base_domain ?? ''))
  const domain = appsDomainFrom(value)
  const invalid = value.trim() !== '' && domain === null
  const isSaved = domain !== null && domain === saved
  // A proxy in front owns the certificate, so there is no contact to ask for.
  const wantsCert = !settings.tls_terminated_upstream
  const knownEmail =
    settings.acme_email ||
    settings.suggested_acme_email ||
    https?.default_email ||
    ''
  const email = knownEmail || typedEmail.trim()
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!domain || isSaved) return
    update.mutate(
      {
        ...settings,
        primary_domain: domain,
        ...(wantsCert ? { acme_enabled: true, acme_email: email } : {}),
      },
      {
        onSuccess: () => {
          setTyped(undefined)
          void qc.invalidateQueries({ queryKey: httpsStatusKey })
        },
      },
    )
  }
  return (
    <form onSubmit={submit} className="space-y-2">
      <label htmlFor={id} className="block text-base font-medium">
        {t('dashboardName.label')}
      </label>
      <div className="flex flex-wrap gap-2">
        <div className="min-w-48 flex-1">
          <AuthInput
            id={id}
            icon={GlobeGlassIcon}
            value={value}
            inputMode="url"
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            placeholder={t('address.dashboardExample')}
            aria-invalid={invalid || update.isError}
            aria-describedby={`${id}-state`}
            valid={isSaved}
            onChange={(e) => {
              update.reset()
              setTyped(e.target.value)
            }}
          />
        </div>
        {wantsCert && !knownEmail && !isSaved ? (
          <div className="min-w-48 flex-1">
            <AuthInput
              icon={MailGlassIcon}
              type="email"
              required
              autoComplete="email"
              aria-label={t('dashboardName.email')}
              placeholder={t('dashboardName.email')}
              value={typedEmail}
              onChange={(e) => setTypedEmail(e.target.value)}
            />
          </div>
        ) : null}
        <Button
          type="submit"
          variant="outline"
          disabled={!domain || isSaved || update.isPending}
        >
          {t(isSaved ? 'appsDomain.saved' : 'appsDomain.save')}
        </Button>
      </div>
      <p
        id={`${id}-state`}
        role="status"
        className="text-sm text-muted-foreground"
      >
        {update.isError ? (
          <span className="text-destructive">{update.error.message}</span>
        ) : invalid ? (
          <span className="text-destructive">{t('appsDomain.invalid')}</span>
        ) : (
          t('dashboardName.hint')
        )}
      </p>
    </form>
  )
}

// ref: ee7fd05318e0
