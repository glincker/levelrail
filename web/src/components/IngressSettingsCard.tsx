import { zodResolver } from '@hookform/resolvers/zod'
import { useQuery } from '@tanstack/react-query'
import { Controller, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import {
  CheckGlassIcon,
  CopyGlassIcon,
  GlobeGlassIcon,
  LockGlassIcon,
  MailGlassIcon,
  NetworkGlassIcon,
  ShieldCheckGlassIcon,
  UserGlassIcon,
} from '@thesvg/ui-react'
import type { CertificateStatus } from '../queries/certificates'
import type { DomainCheckStatus } from '../queries/domainCheck'
import type { IngressSettings } from '../queries/domains'
import {
  useIngressDomainCheck,
  useUpdateIngressSettings,
} from '../queries/domains'
import { userListQueryOptions } from '../queries/users'
import { useAuthUsername } from '../hooks/useAuthUsername'
import { useCopyToClipboard } from '../hooks/useCopyToClipboard'
import { DOMAIN_PATTERN } from '../lib/domainSuggestions'
import { activeClient } from '../lib/cliCommand'
import { shellArg } from '../lib/certHub'
import { AcmeBlockedNotice } from './AcmeBlockedNotice'
import { CliHints, type CliHintItem } from './cli/CliHints'
import { DomainCheckPanel } from './DomainDnsCheck'
import { IngressDns01Switch } from './IngressDns01Switch'
import { IngressCloudflareSwitch } from './IngressCloudflareSwitch'
import { IngressFallbackCertsCard } from './IngressFallbackCertsCard'
import { IngressUpstreamFields } from './IngressUpstreamFields'
import { StatusPill } from './kit/StatusPill'
import type { Tone } from './kit/tone'
import { PrimaryDomainField } from './PrimaryDomainField'
import { SettingRow } from './settingsKit/SettingRow'
import { SuggestInput, type SuggestItem } from './settingsKit/SuggestInput'
import { SettingsSection } from './settingsKit/SettingsSection'
import {
  SettingsPage,
  SettingsPageIndex,
  SettingsSectionList,
} from './settingsKit/settingsPage'
import { isValidPublicPort, publicPortError } from '../lib/publicPort'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { FieldError } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Summary } from '@/components/ui/summary'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'

const STAGING_DIRECTORY =
  'https://acme-staging-v02.api.letsencrypt.org/directory'

// Matches the server's validation: the email is only checked while ACME is on.
// Messages are i18n keys under ingressPage.errors.
const ingressSettingsSchema = z
  .object({
    primaryDomain: z.string().trim(),
    acmeEnabled: z.boolean(),
    acmeEmail: z.string().trim(),
    acmeDirectoryUrl: z.string().trim(),
    hstsEnabled: z.boolean(),
    tlsTerminatedUpstream: z.boolean(),
    publicHttpsPort: z
      .string()
      .trim()
      .refine(isValidPublicPort, { message: publicPortError }),
  })
  .superRefine((data, ctx) => {
    if (data.primaryDomain && !DOMAIN_PATTERN.test(data.primaryDomain)) {
      ctx.addIssue({
        code: 'custom',
        message: 'domainInvalid',
        path: ['primaryDomain'],
      })
    }
    if (data.acmeEnabled) {
      if (!data.acmeEmail) {
        ctx.addIssue({
          code: 'custom',
          message: 'emailRequired',
          path: ['acmeEmail'],
        })
      } else if (!z.string().email().safeParse(data.acmeEmail).success) {
        ctx.addIssue({
          code: 'custom',
          message: 'emailInvalid',
          path: ['acmeEmail'],
        })
      }
    }
  })

type IngressSettingsFormValues = z.infer<typeof ingressSettingsSchema>

const domainTone: Record<DomainCheckStatus, Tone> = {
  connected: 'success',
  propagating: 'info',
  not_resolving: 'warning',
  resolves_elsewhere: 'danger',
  unconfigured: 'neutral',
}

const certTone: Record<CertificateStatus['status'], Tone> = {
  healthy: 'success',
  expiring_soon: 'warning',
  expired: 'danger',
}

// Shows which host the server advertises and whether it was configured or
// guessed, since that decides whether the DNS check below can be trusted.
function IngressDomainCheck({ domain }: { domain: string }) {
  const { t } = useTranslation('ingressSettings')
  const { data, isFetching, refetch } = useIngressDomainCheck()
  const { copied, copy } = useCopyToClipboard()
  if (!data?.configured) return null

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
        <span>{t('ingressPage.domain.advertised')}</span>
        <code className="font-mono text-foreground">{data.expected_host}</code>
        <Button
          type="button"
          size="icon-sm"
          variant="ghost"
          onClick={() => {
            copy(data.expected_host ?? '')
          }}
          aria-label={
            copied
              ? t('ingressPage.domain.copied')
              : t('ingressPage.domain.copy')
          }
        >
          {copied ? (
            <CheckGlassIcon className="size-4" />
          ) : (
            <CopyGlassIcon className="size-4" />
          )}
        </Button>
        <Badge variant={data.host_inferred ? 'muted' : 'success'}>
          {data.host_inferred
            ? t('ingressPage.domain.inferred')
            : t('ingressPage.domain.configured')}
        </Badge>
      </div>
      <DomainCheckPanel
        domain={domain}
        data={data}
        isFetching={isFetching}
        onRefetch={() => {
          void refetch()
        }}
      />
    </div>
  )
}

function DomainStatus({ cert }: { cert?: CertificateStatus }) {
  const { t } = useTranslation('ingressSettings')
  const { data } = useIngressDomainCheck()
  return (
    <>
      {data?.configured ? (
        <StatusPill
          size="sm"
          tone={domainTone[data.status]}
          live={data.status === 'propagating'}
          label={t(`ingressPage.domain.status.${data.status}`)}
        />
      ) : null}
      {cert ? (
        <StatusPill
          size="sm"
          tone={certTone[cert.status]}
          icon={<LockGlassIcon size="1em" aria-hidden="true" />}
          label={t(`ingressPage.domain.cert.${cert.status}`)}
        />
      ) : null}
    </>
  )
}

// The signed-in account and the first admin, the two addresses the server knows.
function useEmailSuggestions(settings: IngressSettings): SuggestItem[] {
  const { t } = useTranslation('ingressSettings')
  const username = useAuthUsername()
  const users = useQuery({ ...userListQueryOptions(), retry: false })
  const me = users.data?.find(
    (u) => u.email === username || u.display_name === username,
  )?.email
  const out: SuggestItem[] = []
  const icon = <UserGlassIcon size="1em" />
  if (me) {
    out.push({
      key: 'me',
      value: me.toLowerCase(),
      reason: t('ingressPage.suggest.reason.account'),
      icon,
    })
  }
  const admin = settings.suggested_acme_email?.toLowerCase()
  if (admin && admin !== me?.toLowerCase()) {
    out.push({
      key: 'admin',
      value: admin,
      reason: t('ingressPage.suggest.reason.firstAdmin'),
      icon: <MailGlassIcon size="1em" />,
    })
  }
  return out
}

function toFieldValues(settings: IngressSettings): IngressSettingsFormValues {
  return {
    primaryDomain: settings.primary_domain ?? '',
    acmeEnabled: settings.acme_enabled,
    acmeEmail: settings.acme_email ?? settings.suggested_acme_email ?? '',
    acmeDirectoryUrl: settings.acme_directory_url ?? '',
    hstsEnabled: settings.hsts_enabled,
    tlsTerminatedUpstream: settings.tls_terminated_upstream ?? false,
    publicHttpsPort: settings.public_https_port
      ? String(settings.public_https_port)
      : '',
  }
}

function toIngressSettings(values: IngressSettingsFormValues): IngressSettings {
  return {
    primary_domain: values.primaryDomain,
    acme_enabled: values.acmeEnabled,
    acme_email: values.acmeEmail,
    acme_directory_url: values.acmeDirectoryUrl,
    hsts_enabled: values.hstsEnabled,
    tls_terminated_upstream: values.tlsTerminatedUpstream,
    public_https_port: values.publicHttpsPort
      ? Number(values.publicHttpsPort)
      : 0,
  }
}

function ingressCommands(
  settings: IngressSettings,
): Array<Omit<CliHintItem, 'label'>> {
  const cli = activeClient()
  const items: Array<Omit<CliHintItem, 'label'>> = [
    { id: 'get', command: `${cli} settings ingress get` },
  ]
  if (settings.primary_domain) {
    items.push({
      id: 'domain',
      command: `${cli} settings ingress set --primary-domain ${shellArg(settings.primary_domain)}`,
    })
  }
  if (settings.acme_email) {
    items.push({
      id: 'acme',
      command: `${cli} settings ingress set --acme-enabled --acme-email ${shellArg(settings.acme_email)}`,
    })
  }
  items.push(
    { id: 'dns01', command: `${cli} settings ingress dns01 show` },
    { id: 'cloudflare', command: `${cli} settings ingress cloudflare show` },
    { id: 'hsts', command: `${cli} settings ingress set --hsts-enabled` },
  )
  return items
}

// The platform-wide ingress settings (PUT /api/v1/settings/ingress) as
// grouped rows. Switches that apply at once (DNS-01, Cloudflare, fallback
// certificates) sit beside the form fields but save on their own.
export function IngressSettingsCard({
  settings,
  primaryCert,
}: {
  settings: IngressSettings
  primaryCert?: CertificateStatus
}) {
  const { t } = useTranslation('ingressSettings')
  const updateSettings = useUpdateIngressSettings({ inlineError: true })
  const { control, register, handleSubmit, formState, watch, setValue, reset } =
    useForm<IngressSettingsFormValues>({
      resolver: zodResolver(ingressSettingsSchema),
      values: toFieldValues(settings),
      resetOptions: { keepDirtyValues: true },
    })
  const errorText = (message?: string) =>
    message
      ? {
          message: t(`ingressPage.errors.${message}`, {
            defaultValue: message,
          }),
        }
      : undefined

  const onSubmit = handleSubmit((values) => {
    updateSettings.mutate(toIngressSettings(values), {
      onSuccess: () => {
        toast.add({ title: t('ingressPage.saved'), type: 'success' })
      },
    })
  })

  const emailItems = useEmailSuggestions(settings)
  const domainCheck = useIngressDomainCheck()
  const acmeOn = watch('acmeEnabled')
  const upstream = watch('tlsTerminatedUpstream')
  const hstsOn = watch('hstsEnabled')
  const directory = watch('acmeDirectoryUrl')
  // HSTS only makes sense once browsers get a trusted certificate.
  const hstsBlocked = !hstsOn && !acmeOn && !upstream
  const mode = settings.tls_terminated_upstream
    ? { tone: 'info' as const, label: t('ingressPage.certs.modeProxy') }
    : settings.acme_enabled
      ? { tone: 'success' as const, label: t('ingressPage.certs.modeAcme') }
      : { tone: 'neutral' as const, label: t('ingressPage.certs.modeSelf') }
  const showBar =
    formState.isDirty || updateSettings.isPending || updateSettings.isError

  return (
    <form
      onSubmit={(e) => {
        void onSubmit(e)
      }}
      className="space-y-6"
      aria-label={t('ingressPage.formLabel')}
    >
      <AcmeBlockedNotice settings={settings} />
      <SettingsPage pageKey="platform-ingress">
        <SettingsPageIndex label={t('ingressPage.index')} />

        <SettingsSectionList>
          <SettingsSection
            icon={<GlobeGlassIcon size="1.2em" />}
            id="ingress-domain"
            title={t('ingressPage.domain.title')}
            description={t('ingressPage.domain.description')}
            keywords="primary domain dns address"
            summary={settings.primary_domain ?? t('ingressPage.summary.notSet')}
            modified={Boolean(settings.primary_domain)}
            attention={
              domainCheck.data?.configured &&
              (domainCheck.data.status === 'not_resolving' ||
                domainCheck.data.status === 'resolves_elsewhere')
                ? {
                    label: t(
                      `ingressPage.domain.status.${domainCheck.data.status}`,
                    ),
                  }
                : undefined
            }
            actions={
              <CliHints
                title={t('ingressPage.cli.title')}
                items={ingressCommands(settings).map((c) => ({
                  ...c,
                  label: t(`ingressPage.cli.${c.id}`),
                }))}
              />
            }
          >
            <SettingRow
              label={t('ingressPage.domain.label')}
              htmlFor="primary-domain"
              hint={t('ingressPage.domain.hint')}
              info={t('ingressPage.domain.info')}
              status={
                settings.primary_domain ? (
                  <DomainStatus cert={primaryCert} />
                ) : null
              }
              control={
                <Controller
                  control={control}
                  name="primaryDomain"
                  render={({ field }) => (
                    <PrimaryDomainField
                      id="primary-domain"
                      value={field.value}
                      onChange={field.onChange}
                      onBlur={field.onBlur}
                      settings={settings}
                      invalid={Boolean(formState.errors.primaryDomain)}
                    />
                  )}
                />
              }
            >
              {formState.errors.primaryDomain || settings.primary_domain ? (
                <div className="space-y-2">
                  <FieldError
                    errors={[
                      errorText(formState.errors.primaryDomain?.message),
                    ]}
                  />
                  {settings.primary_domain ? (
                    <details className="group">
                      <Summary className="text-xs font-medium text-muted-foreground hover:text-foreground">
                        {t('ingressPage.domain.details')}
                      </Summary>
                      <div className="mt-2">
                        <IngressDomainCheck domain={settings.primary_domain} />
                      </div>
                    </details>
                  ) : null}
                </div>
              ) : null}
            </SettingRow>
          </SettingsSection>

          <SettingsSection
            icon={<LockGlassIcon size="1.2em" />}
            id="ingress-certs"
            title={t('ingressPage.certs.title')}
            description={t('ingressPage.certs.description')}
            keywords="acme lets encrypt email staging dns-01 fallback certificate"
            summary={mode.label}
            modified={
              settings.acme_enabled || Boolean(settings.acme_directory_url)
            }
            status={
              <StatusPill size="sm" tone={mode.tone} label={mode.label} />
            }
          >
            <SettingRow
              label={t('ingressPage.certs.acmeLabel')}
              htmlFor="acme-enabled"
              hint={
                acmeOn
                  ? t('ingressPage.certs.acmeOn')
                  : t('ingressPage.certs.acmeOff')
              }
              info={t('ingressPage.certs.acmeInfo')}
              control={
                <Controller
                  control={control}
                  name="acmeEnabled"
                  render={({ field }) => (
                    <Switch
                      id="acme-enabled"
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                  )}
                />
              }
            >
              {acmeOn ? (
                <div className="grid gap-3 sm:grid-cols-2">
                  <div className="space-y-1">
                    <label
                      htmlFor="acme-email"
                      className="text-xs font-medium text-foreground"
                    >
                      {t('ingressPage.certs.emailLabel')}
                    </label>
                    <Controller
                      control={control}
                      name="acmeEmail"
                      render={({ field }) => (
                        <SuggestInput
                          id="acme-email"
                          ref={field.ref}
                          name={field.name}
                          value={field.value}
                          onChange={field.onChange}
                          onBlur={field.onBlur}
                          onPick={(item) => {
                            field.onChange(item.value)
                          }}
                          items={emailItems.filter(
                            (i) =>
                              i.value !== field.value &&
                              i.value.includes(
                                field.value.trim().toLowerCase(),
                              ),
                          )}
                          listLabel={t('ingressPage.suggest.emailList')}
                          type="email"
                          placeholder="ops@example.com"
                          aria-invalid={
                            Boolean(formState.errors.acmeEmail) || undefined
                          }
                        />
                      )}
                    />
                    <FieldError
                      errors={[errorText(formState.errors.acmeEmail?.message)]}
                    />
                  </div>
                  <div className="space-y-1">
                    <div className="flex items-center justify-between gap-2">
                      <label
                        htmlFor="acme-directory-url"
                        className="text-xs font-medium text-foreground"
                      >
                        {t('ingressPage.certs.directoryLabel')}
                      </label>
                      <Button
                        type="button"
                        size="xs"
                        variant="ghost"
                        onClick={() => {
                          setValue(
                            'acmeDirectoryUrl',
                            directory === STAGING_DIRECTORY
                              ? ''
                              : STAGING_DIRECTORY,
                            { shouldDirty: true },
                          )
                        }}
                      >
                        {directory === STAGING_DIRECTORY
                          ? t('ingressPage.certs.useProduction')
                          : t('ingressPage.certs.useStaging')}
                      </Button>
                    </div>
                    <Input
                      id="acme-directory-url"
                      {...register('acmeDirectoryUrl')}
                      className="font-mono"
                      placeholder="https://acme-v02.api.letsencrypt.org/directory"
                    />
                    <p className="text-xs text-muted-foreground">
                      {t('ingressPage.certs.directoryHint')}
                    </p>
                  </div>
                </div>
              ) : null}
            </SettingRow>
            <IngressDns01Switch />
            <IngressFallbackCertsCard />
          </SettingsSection>

          <SettingsSection
            icon={<NetworkGlassIcon size="1.2em" />}
            id="ingress-visitors"
            title={t('ingressPage.visitors.title')}
            description={t('ingressPage.visitors.description')}
            keywords="cloudflare proxy upstream port"
            summary={
              settings.tls_terminated_upstream
                ? t('ingressPage.summary.proxy')
                : t('ingressPage.summary.direct')
            }
            modified={
              Boolean(settings.tls_terminated_upstream) ||
              Boolean(settings.public_https_port)
            }
            attention={
              settings.trusted_proxies_missing
                ? { label: t('ingressPage.summary.proxiesMissing') }
                : undefined
            }
          >
            <IngressCloudflareSwitch />
            <IngressUpstreamFields
              settings={settings}
              upstream={upstream}
              onUpstreamChange={(next) => {
                setValue('tlsTerminatedUpstream', next, { shouldDirty: true })
              }}
              port={watch('publicHttpsPort')}
              onPortChange={(next) => {
                setValue('publicHttpsPort', next, {
                  shouldDirty: true,
                  shouldValidate: true,
                })
              }}
              invalid={Boolean(formState.errors.publicHttpsPort)}
            />
          </SettingsSection>

          <SettingsSection
            icon={<ShieldCheckGlassIcon size="1.2em" />}
            id="ingress-headers"
            title={t('ingressPage.headers.title')}
            description={t('ingressPage.headers.description')}
            keywords="hsts security headers"
            summary={
              settings.hsts_enabled
                ? t('ingressPage.summary.hstsOn')
                : t('ingressPage.summary.hstsOff')
            }
            modified={settings.hsts_enabled}
          >
            <SettingRow
              label={t('ingressPage.headers.hstsLabel')}
              htmlFor="hsts-enabled"
              hint={t('ingressPage.headers.hstsHint')}
              info={t('ingressPage.headers.hstsInfo')}
              disabled={hstsBlocked}
              fix={
                hstsBlocked ? (
                  <>
                    <span className="text-muted-foreground">
                      {t('ingressPage.headers.needsCert')}
                    </span>
                    <Button
                      type="button"
                      size="xs"
                      variant="outline"
                      onClick={() => {
                        setValue('acmeEnabled', true, { shouldDirty: true })
                        document.getElementById('acme-enabled')?.focus()
                      }}
                    >
                      {t('ingressPage.headers.turnOnCerts')}
                    </Button>
                  </>
                ) : null
              }
              control={
                <Controller
                  control={control}
                  name="hstsEnabled"
                  render={({ field }) => (
                    <Switch
                      id="hsts-enabled"
                      checked={field.value}
                      disabled={hstsBlocked}
                      onCheckedChange={field.onChange}
                    />
                  )}
                />
              }
            />
          </SettingsSection>
        </SettingsSectionList>
      </SettingsPage>

      {showBar ? (
        <div
          role="region"
          aria-label={t('ingressPage.bar.label')}
          className="sticky bottom-3 z-10 flex flex-wrap items-center gap-3 rounded-xl border border-border bg-popover/95 px-4 py-2.5 shadow-floating backdrop-blur"
        >
          {updateSettings.isError ? (
            <p role="alert" className="min-w-0 flex-1 text-sm text-destructive">
              {updateSettings.error.message}
            </p>
          ) : (
            <p className="min-w-0 flex-1 text-sm text-muted-foreground">
              {t('ingressPage.bar.unsaved')}
            </p>
          )}
          <Button
            type="button"
            size="sm"
            variant="ghost"
            disabled={updateSettings.isPending || !formState.isDirty}
            onClick={() => {
              reset(toFieldValues(settings), { keepDirtyValues: false })
              updateSettings.reset()
            }}
          >
            {t('ingressPage.bar.discard')}
          </Button>
          <Button type="submit" size="sm" disabled={updateSettings.isPending}>
            {updateSettings.isPending
              ? t('ingressPage.bar.saving')
              : t('ingressPage.bar.save')}
          </Button>
        </div>
      ) : null}
    </form>
  )
}
