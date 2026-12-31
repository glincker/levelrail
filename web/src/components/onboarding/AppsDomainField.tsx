import { LoadError } from '@/components/LoadError'
import { useId, useState } from 'react'
import type { FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  CopyGlassIcon,
  GlobeGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useDebouncedValue } from '../../hooks/useDebouncedValue'
import { copyText } from '../../lib/clipboard'
import { appsDomainFrom, suggestedAppsDomains } from '../../lib/appsDomain'
import { NO_AUTOFILL } from '../../lib/noAutofill'
import {
  ingressSettingsQueryOptions,
  useUpdateIngressSettings,
} from '../../queries/domains'
import { useDomainCheck } from '../../queries/domainCheck'
import { useServerAddress } from '../../queries/serverAddress'
import { AuthInput, AuthInputAction } from '../auth/AuthInput'
import { PasteAction } from '../auth/PasteAction'
import { useOnboardingFlow } from './onboardingContext'

const CHECK_DELAY_MS = 500

function CopyCell({ label, value }: { label: string; value: string }) {
  const { t } = useTranslation('onboarding')
  return (
    <div className="min-w-0">
      <dt className="text-sm text-muted-foreground">{label}</dt>
      <dd className="flex min-w-0 items-center gap-1">
        <span className="min-w-0 font-mono text-sm wrap-anywhere">{value}</span>
        <Button
          type="button"
          size="icon-sm"
          variant="ghost"
          className="shrink-0"
          aria-label={t('appsDomain.copyValue', { value })}
          title={t('appsDomain.copyValue', { value })}
          onClick={() => {
            void copyText(value)
          }}
        >
          <CopyGlassIcon aria-hidden="true" />
        </Button>
      </dd>
    </div>
  )
}

/** The records to add, one row per address this server has. */
export function DnsRecords({ name }: { name: string }) {
  const { t } = useTranslation('onboarding')
  const { data: address } = useServerAddress()
  const records = [
    { type: 'A', value: address?.ipv4 },
    { type: 'AAAA', value: address?.ipv6 },
  ].filter((r): r is { type: string; value: string } => Boolean(r.value))
  return records.map(({ type, value }) => (
    <dl
      key={type}
      className="grid grid-cols-[auto_1fr_1fr] gap-x-6 rounded-xl bg-foreground/4 px-4 py-2.5"
    >
      <div>
        <dt className="text-sm text-muted-foreground">
          {t('appsDomain.record.type')}
        </dt>
        <dd className="flex min-h-7 items-center font-mono text-sm font-semibold">
          {type}
        </dd>
      </div>
      <CopyCell label={t('appsDomain.record.name')} value={name} />
      <CopyCell label={t('appsDomain.record.value')} value={value} />
    </dl>
  ))
}

/** What DNS says about a name under the domain, with the records to add while it does not point here. */
function DnsState({ domain }: { domain: string }) {
  const { t } = useTranslation('onboarding')
  // A wildcard record answers for any name, so one probe name stands for every app.
  const check = useDomainCheck('', `app.${domain}`)
  if (check.isPending) return <>{t('appsDomain.checking')}</>
  if (check.isError)
    return (
      <LoadError error={check.error} onRetry={() => void check.refetch()} />
    )
  if (check.data.status === 'connected')
    return (
      <span className="flex items-center gap-1.5 text-tone-success">
        <CircleCheckGlassIcon aria-hidden="true" className="size-4.5" />
        {t('appsDomain.connected')}
      </span>
    )
  return (
    <div className="space-y-2">
      <p>
        {check.data.status === 'resolves_elsewhere'
          ? t('appsDomain.elsewhere')
          : t('appsDomain.missing')}
      </p>
      <DnsRecords name={`*.${domain}`} />
      <p>{t('appsDomain.watching')}</p>
    </div>
  )
}

/** AppsDomainField saves the domain new apps get a name under, checking its DNS while you type. */
export function AppsDomainField() {
  const { t } = useTranslation('onboarding')
  const { setDraft } = useOnboardingFlow()
  const id = useId()
  const ingress = useQuery(ingressSettingsQueryOptions())
  const settings = ingress.data
  const { data: address } = useServerAddress()
  const update = useUpdateIngressSettings({ inlineError: true })
  const [typed, setTyped] = useState<string>()
  const saved = settings?.apps_base_domain ?? ''
  const value = typed ?? saved
  const domain = appsDomainFrom(value)
  const settled = useDebouncedValue(domain, CHECK_DELAY_MS)
  if (ingress.isError && !settings) {
    return (
      <LoadError error={ingress.error} onRetry={() => void ingress.refetch()} />
    )
  }
  if (!settings) return null

  const invalid = value.trim() !== '' && domain === null
  const isSaved = domain !== null && domain === saved
  const set = (next: string) => {
    update.reset()
    setTyped(next)
    setDraft({ domain: appsDomainFrom(next) ?? undefined })
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (domain && !isSaved)
      update.mutate(
        { ...settings, apps_base_domain: domain },
        { onSuccess: () => setTyped(undefined) },
      )
  }
  return (
    <form onSubmit={submit} className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <label htmlFor={id} className="text-base font-medium">
          {t('appsDomain.label')}
        </label>
        {value === ''
          ? suggestedAppsDomains(address?.public_host).map((name) => (
              <Button
                key={name}
                type="button"
                size="sm"
                variant="outline"
                onClick={() => set(name)}
              >
                {name}
              </Button>
            ))
          : null}
      </div>
      <div className="flex gap-2">
        <div className="min-w-0 flex-1">
          <AuthInput
            id={id}
            icon={GlobeGlassIcon}
            value={value}
            inputMode="url"
            {...NO_AUTOFILL}
            autoCapitalize="none"
            spellCheck={false}
            placeholder={t('address.appsExample')}
            aria-invalid={invalid || update.isError}
            aria-describedby={`${id}-state`}
            valid={isSaved}
            onChange={(e) => set(e.target.value)}
            actions={
              value === '' ? (
                <PasteAction fieldId={id} onPaste={set} />
              ) : (
                <AuthInputAction
                  icon={XGlassIcon}
                  label={t('field.clear')}
                  onClick={() => set('')}
                />
              )
            }
          />
        </div>
        <Button
          type="submit"
          variant="outline"
          disabled={!domain || isSaved || update.isPending}
        >
          {t(isSaved ? 'appsDomain.saved' : 'appsDomain.save')}
        </Button>
      </div>
      <div
        id={`${id}-state`}
        role="status"
        className="min-h-6 text-sm text-muted-foreground"
      >
        {update.isError ? (
          <span className="text-destructive">{update.error.message}</span>
        ) : invalid ? (
          <span className="text-destructive">{t('appsDomain.invalid')}</span>
        ) : settled && settled === domain ? (
          <DnsState domain={settled} />
        ) : (
          t('appsDomain.hint', { example: `app.${domain ?? 'example.com'}` })
        )}
      </div>
    </form>
  )
}

// ref: 9e50573b3866
