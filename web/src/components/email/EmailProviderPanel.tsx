// spec: a609a6002291

import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { zodResolver } from '@hookform/resolvers/zod'
import { Controller, useForm } from 'react-hook-form'
import { ExternalLinkGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Summary } from '@/components/ui/summary'
import { Switch } from '@/components/ui/switch'
import { cn } from '@/lib/utils'
import {
  useCreateEmailProvider,
  useUpdateEmailProvider,
  type EmailProvider,
} from '../../queries/emailProviders'
import { EmailField } from './EmailField'
import { EmailSecretField } from './EmailSecretField'
import { ProviderMark } from './ProviderMark'
import {
  defaultProviderValues,
  emailProviderSchema,
  FROM_OVERRIDE_BACKENDS,
  SMTP_BACKENDS,
  toProviderPayload,
  type EmailForm,
  type EmailProviderFormInput,
  type EmailProviderFormOutput,
} from './emailProviderForm'
import type { EmailProviderPreset } from './emailProviderPresets'
import { EMAIL_PROVIDERS, SES_SMTP_PORTS, SMTP_PRESETS } from './emailProviders'
import { INPUT_RECESSED, PRESS } from './emailStyles'
import { PasteToFill, type PasteFilled } from '../forms/PasteToFill'
import { parseSmtpPaste, type SmtpPaste } from './smtpPaste'

interface Props {
  /** The stored provider being edited; undefined while adding. */
  provider?: EmailProvider
  /** The template an added provider starts from. */
  preset?: EmailProviderPreset
  /** Which slot an added provider will take, for the heading. */
  role: 'primary' | 'backup'
  sharedFrom: string
  sesRegions: string[]
  /** Unused when guided, which has its own way back. */
  onClose?: () => void
  /** Asks for the credential alone and hands the result over instead of saving it. */
  guided?: { submitLabel: string; onSubmit: (payload: EmailProvider) => void }
}

function RegionSelect({
  form,
  id,
  regions,
}: {
  form: EmailForm
  id: string
  regions: string[]
}) {
  const { t } = useTranslation('settingsEmail')
  return (
    <Controller
      control={form.control}
      name="sesRegion"
      render={({ field }) => (
        <Select value={field.value} onValueChange={field.onChange}>
          <SelectTrigger id={id} className={`w-full ${INPUT_RECESSED}`}>
            <SelectValue
              placeholder={t('emailDelivery.ses.regionPlaceholder')}
            />
          </SelectTrigger>
          <SelectContent>
            {regions.map((r) => (
              <SelectItem key={r} value={r}>
                {r}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      )}
    />
  )
}

/** EmailProviderPanel edits one provider and shows only the fields its backend uses. */
export function EmailProviderPanel({
  provider,
  preset,
  role,
  sharedFrom,
  sesRegions,
  onClose,
  guided,
}: Readonly<Props>) {
  const { t } = useTranslation('settingsEmail')
  const uid = useId()
  const create = useCreateEmailProvider()
  const update = useUpdateEmailProvider()
  const saving = create.isPending || update.isPending
  const error = create.error ?? update.error

  const form = useForm<
    EmailProviderFormInput,
    unknown,
    EmailProviderFormOutput
  >({
    resolver: zodResolver(emailProviderSchema),
    defaultValues: preset
      ? {
          ...defaultProviderValues(preset.backend),
          ...preset.defaults,
        }
      : defaultProviderValues(provider?.backend, provider),
  })
  const { register, control, formState, watch, setValue } = form
  const err = formState.errors
  const backend = watch('backend')
  const region = watch('sesRegion')
  const sameBackend = !provider || provider.backend === backend
  // Stored credential flags only describe the backend the row was saved with.
  const stored = sameBackend ? provider : undefined
  const providerId = sameBackend ? provider?.id : undefined
  const fid = (name: string) => `${uid}-${name}`
  const hint = preset
    ? t(`emailPresets.items.${preset.id}.credentialHint`)
    : undefined
  // Only a plain SMTP relay may run without a login.
  const required = Boolean(guided) && preset?.id !== 'smtp'
  const grid = (wide: string) =>
    cn('grid gap-3 sm:grid-cols-2', guided ? 'gap-4' : wide)
  const hideBackend = Boolean(preset && preset.id !== 'smtp')
  const needsSharedFrom =
    !sharedFrom &&
    (!FROM_OVERRIDE_BACKENDS.has(backend) || !watch('fromOverride'))

  const onSubmit = form.handleSubmit((values) => {
    const payload = toProviderPayload(values, provider?.enabled)
    if (guided) {
      guided.onSubmit(payload)
      return
    }
    if (provider?.id) {
      update.mutate({ ...payload, id: provider.id }, { onSuccess: onClose })
    } else {
      create.mutate(payload, { onSuccess: onClose })
    }
  })

  function fillFromSmtp(smtp: SmtpPaste): PasteFilled {
    const before = form.getValues()
    const opts = { shouldDirty: true }
    // A guided setup asks for the sender on its own step.
    const from = guided ? '' : smtp.from
    setValue('smtpHost', smtp.host, opts)
    if (smtp.port !== null) setValue('smtpPort', smtp.port, opts)
    setValue('smtpUsername', smtp.username, opts)
    setValue('smtpPassword', smtp.password, opts)
    if (smtp.tlsMode !== null) setValue('tlsMode', smtp.tlsMode, opts)
    if (from) setValue('fromOverride', from, opts)
    const filled = [
      t('emailDelivery.smtp.host'),
      smtp.port !== null && t('emailDelivery.smtp.port'),
      smtp.username && t('emailDelivery.username'),
      smtp.password && t('emailDelivery.password'),
      smtp.tlsMode !== null && t('emailDelivery.security.tlsMode'),
      from && t('emailProviders.panel.fromOverride'),
    ].filter((f): f is string => Boolean(f))
    return {
      what: t('paste.what'),
      fields: filled,
      note: guided && smtp.from ? t('paste.fromLater') : undefined,
      undo: () => {
        for (const key of [
          'smtpHost',
          'smtpPort',
          'smtpUsername',
          'smtpPassword',
          'tlsMode',
          'fromOverride',
        ] as const) {
          setValue(key, before[key])
        }
      },
    }
  }

  const heading = provider
    ? t('emailProviders.panel.editTitle', {
        role: t(`emailProviders.roles.${provider.role ?? role}`),
      })
    : t('emailProviders.panel.addTitle', {
        role: t(`emailProviders.roles.${role}`),
      })

  const security = (
    <div className={cn(grid('lg:grid-cols-4'), 'items-end')}>
      <EmailField
        id={fid('tls-mode')}
        label={t('emailDelivery.security.tlsMode')}
      >
        <Controller
          control={control}
          name="tlsMode"
          render={({ field }) => (
            <Select value={field.value} onValueChange={field.onChange}>
              <SelectTrigger
                id={fid('tls-mode')}
                className={`w-full ${INPUT_RECESSED}`}
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {(['auto', 'starttls', 'tls', 'none'] as const).map((m) => (
                  <SelectItem key={m} value={m}>
                    {t(`emailDelivery.security.modes.${m}`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}
        />
      </EmailField>
      <Controller
        control={control}
        name="tlsVerify"
        render={({ field }) => (
          <label className="flex h-8 items-center gap-2 text-sm">
            <Switch
              size="sm"
              checked={field.value}
              onCheckedChange={field.onChange}
              aria-label={t('emailDelivery.security.verify')}
            />
            {t('emailDelivery.security.verify')}
          </label>
        )}
      />
      {watch('tlsVerify') ? null : (
        <Alert variant="destructive" className="sm:col-span-2">
          <AlertDescription>
            {t('emailDelivery.security.verifyOff')}
          </AlertDescription>
        </Alert>
      )}
    </div>
  )

  return (
    <form
      onSubmit={(e) => {
        void onSubmit(e)
      }}
      aria-label={heading}
      className={
        guided
          ? 'space-y-4'
          : 'space-y-3 rounded-lg border border-border bg-background/60 p-3 shadow-inner'
      }
    >
      {!provider && backend === 'smtp' ? (
        <PasteToFill
          secret
          label={t('paste.label')}
          accepts={t('paste.accepts')}
          placeholder="smtp://user:password@smtp.example.com:587"
          parse={parseSmtpPaste}
          fill={fillFromSmtp}
        />
      ) : null}
      {preset ? (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <ProviderMark
            logoId={preset.logoId}
            label={t(`emailPresets.items.${preset.id}.name`)}
            generic={preset.id === 'smtp'}
          />
          <p
            className={cn(
              'min-w-0 flex-1 text-muted-foreground',
              guided ? 'text-sm' : 'text-xs',
            )}
          >
            {t(`emailPresets.items.${preset.id}.bestFor`)}
          </p>
          {preset.docsUrl ? (
            <a
              href={preset.docsUrl}
              target="_blank"
              rel="noreferrer"
              className={cn(
                'inline-flex items-center gap-1 underline',
                guided ? 'text-sm' : 'text-xs',
              )}
            >
              {t('emailPresets.docs')}
              <ExternalLinkGlassIcon className="size-4.5" aria-hidden="true" />
            </a>
          ) : null}
        </div>
      ) : null}
      {guided ? null : (
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {hideBackend ? null : (
            <EmailField
              id={fid('backend')}
              label={t('emailProviders.panel.backend')}
            >
              <Controller
                control={control}
                name="backend"
                render={({ field }) => (
                  <Select
                    value={field.value}
                    onValueChange={(v) => {
                      field.onChange(v)
                    }}
                  >
                    <SelectTrigger
                      id={fid('backend')}
                      className={`w-full ${INPUT_RECESSED}`}
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {EMAIL_PROVIDERS.map((p) => (
                        <SelectItem key={p.id} value={p.id}>
                          <span className="flex items-center gap-2">
                            <ProviderMark
                              logoId={p.logoId}
                              label={t(`emailDelivery.providers.${p.labelKey}`)}
                              generic={p.id === 'smtp'}
                            />
                            {t(`emailDelivery.providers.${p.labelKey}`)}
                          </span>
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                )}
              />
            </EmailField>
          )}
          <EmailField id={fid('name')} label={t('emailProviders.panel.name')}>
            <Input
              id={fid('name')}
              className={INPUT_RECESSED}
              {...register('name')}
            />
          </EmailField>
          {FROM_OVERRIDE_BACKENDS.has(backend) ? (
            <EmailField
              id={fid('from')}
              label={t('emailProviders.panel.fromOverride')}
              description={
                sharedFrom
                  ? t('emailProviders.panel.fromOverrideHelp', {
                      from: sharedFrom,
                    })
                  : t('emailProviders.panel.fromOverrideNoShared')
              }
            >
              <Input
                id={fid('from')}
                type="email"
                className={INPUT_RECESSED}
                {...register('fromOverride')}
              />
            </EmailField>
          ) : null}
        </div>
      )}

      {backend === 'smtp' ? (
        <div className="space-y-2">
          {guided && preset?.id !== 'smtp' ? null : (
            <div className="flex flex-wrap items-center gap-1.5">
              <span className="text-xs text-muted-foreground">
                {t('emailDelivery.smtp.presets')}
              </span>
              {SMTP_PRESETS.map((preset) => (
                <button
                  key={preset.name}
                  type="button"
                  onClick={() => {
                    setValue('smtpHost', preset.host, { shouldDirty: true })
                    setValue('smtpPort', preset.port, { shouldDirty: true })
                  }}
                  className={`flex items-center gap-1.5 rounded-full border border-border px-2 py-0.5 text-xs text-muted-foreground transition-colors hover:bg-muted/50 hover:text-foreground ${PRESS}`}
                >
                  <ProviderMark logoId={preset.logoId} label={preset.name} />
                  {preset.name}
                </button>
              ))}
            </div>
          )}
          <div className={grid('lg:grid-cols-4')}>
            <EmailField
              id={fid('smtp-host')}
              label={t('emailDelivery.smtp.host')}
              error={err.smtpHost}
            >
              <Input
                id={fid('smtp-host')}
                className={INPUT_RECESSED}
                placeholder={t('emailDelivery.smtp.hostPlaceholder')}
                {...register('smtpHost')}
              />
            </EmailField>
            <EmailField
              id={fid('smtp-port')}
              label={t('emailDelivery.smtp.port')}
              error={err.smtpPort}
            >
              <Input
                id={fid('smtp-port')}
                type="number"
                className={INPUT_RECESSED}
                {...register('smtpPort')}
              />
            </EmailField>
            <EmailField
              id={fid('smtp-user')}
              label={t('emailDelivery.username')}
            >
              <Input
                id={fid('smtp-user')}
                required={required}
                className={INPUT_RECESSED}
                {...register('smtpUsername')}
              />
            </EmailField>
            <EmailSecretField
              form={form}
              id={fid('smtp-password')}
              name="smtpPassword"
              kind="smtp_password"
              label={t('emailDelivery.password')}
              providerId={providerId}
              hint={hint}
              required={required}
              isSet={stored?.smtp_password_set}
            />
          </div>
        </div>
      ) : null}

      {backend === 'ses' ? (
        <div className={grid('lg:grid-cols-3')}>
          <EmailField
            id={fid('ses-region')}
            label={t('emailDelivery.ses.region')}
            error={err.sesRegion}
            description={t('emailDelivery.ses.regionHelp')}
          >
            <RegionSelect
              form={form}
              id={fid('ses-region')}
              regions={sesRegions}
            />
          </EmailField>
          <EmailField
            id={fid('ses-key-id')}
            label={t('emailDelivery.ses.accessKeyId')}
            error={err.sesAccessKeyId}
          >
            <Input
              id={fid('ses-key-id')}
              className={INPUT_RECESSED}
              {...register('sesAccessKeyId')}
            />
          </EmailField>
          <EmailSecretField
            form={form}
            id={fid('ses-secret')}
            name="sesSecretAccessKey"
            kind="ses_secret_access_key"
            label={t('emailDelivery.ses.secretAccessKey')}
            providerId={providerId}
            hint={hint}
            required={required}
            isSet={stored?.ses_secret_access_key_set}
          />
        </div>
      ) : null}

      {backend === 'ses_smtp' ? (
        <div className="space-y-2">
          <p className="text-xs text-muted-foreground">
            {t('emailProviders.panel.sesSmtpNote')}
          </p>
          <div className={grid('lg:grid-cols-4')}>
            <EmailField
              id={fid('ses-region')}
              label={t('emailDelivery.ses.region')}
              error={err.sesRegion}
              description={
                region
                  ? t('emailDelivery.sesSmtp.derivedHost', { region })
                  : t('emailDelivery.ses.regionHelp')
              }
            >
              <RegionSelect
                form={form}
                id={fid('ses-region')}
                regions={sesRegions}
              />
            </EmailField>
            <EmailField
              id={fid('ses-port')}
              label={t('emailDelivery.smtp.port')}
            >
              <Controller
                control={control}
                name="sesSmtpPort"
                render={({ field }) => (
                  <Select
                    value={String(field.value)}
                    onValueChange={(v) => {
                      field.onChange(Number(v))
                    }}
                  >
                    <SelectTrigger
                      id={fid('ses-port')}
                      className={`w-full ${INPUT_RECESSED}`}
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {SES_SMTP_PORTS.map((p) => (
                        <SelectItem key={p} value={String(p)}>
                          {p === 587
                            ? t('emailDelivery.sesSmtp.port587')
                            : t('emailDelivery.sesSmtp.port465')}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                )}
              />
            </EmailField>
            <EmailField
              id={fid('ses-user')}
              label={t('emailDelivery.username')}
              error={err.sesSmtpUsername}
            >
              <Input
                id={fid('ses-user')}
                className={INPUT_RECESSED}
                {...register('sesSmtpUsername')}
              />
            </EmailField>
            <EmailSecretField
              form={form}
              id={fid('ses-smtp-password')}
              name="sesSmtpPassword"
              kind="ses_smtp_password"
              label={t('emailDelivery.password')}
              providerId={providerId}
              hint={hint}
              required={required}
              isSet={stored?.ses_smtp_password_set}
            />
          </div>
        </div>
      ) : null}

      {backend === 'resend' ? (
        <div className="grid gap-3 sm:grid-cols-2">
          <EmailSecretField
            form={form}
            id={fid('resend-key')}
            name="resendApiKey"
            kind="resend_api_key"
            label={t('emailDelivery.apiKey')}
            providerId={providerId}
            hint={hint}
            required={required}
            isSet={stored?.resend_api_key_set}
          />
        </div>
      ) : null}

      {backend === 'postmark' ? (
        <div className="grid gap-3 sm:grid-cols-2">
          <EmailSecretField
            form={form}
            id={fid('postmark-token')}
            name="postmarkToken"
            kind="postmark_server_token"
            label={t('emailDelivery.postmark.token')}
            providerId={providerId}
            hint={hint}
            required={required}
            isSet={stored?.postmark_server_token_set}
          />
        </div>
      ) : null}

      {backend === 'sendgrid' ? (
        <div className="grid gap-3 sm:grid-cols-2">
          <EmailSecretField
            form={form}
            id={fid('sendgrid-key')}
            name="sendgridApiKey"
            kind="sendgrid_api_key"
            label={t('emailDelivery.apiKey')}
            providerId={providerId}
            hint={hint}
            required={required}
            isSet={stored?.sendgrid_api_key_set}
          />
        </div>
      ) : null}

      {backend === 'mailgun' ? (
        <div className={grid('lg:grid-cols-3')}>
          <EmailField
            id={fid('mg-domain')}
            label={t('emailDelivery.mailgun.domain')}
            error={err.mailgunDomain}
          >
            <Input
              id={fid('mg-domain')}
              className={INPUT_RECESSED}
              placeholder={t('emailDelivery.mailgun.domainPlaceholder')}
              {...register('mailgunDomain')}
            />
          </EmailField>
          <EmailField
            id={fid('mg-region')}
            label={t('emailDelivery.mailgun.region')}
          >
            <Controller
              control={control}
              name="mailgunRegion"
              render={({ field }) => (
                <Select value={field.value} onValueChange={field.onChange}>
                  <SelectTrigger
                    id={fid('mg-region')}
                    className={`w-full ${INPUT_RECESSED}`}
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="us">
                      {t('emailDelivery.mailgun.us')}
                    </SelectItem>
                    <SelectItem value="eu">
                      {t('emailDelivery.mailgun.eu')}
                    </SelectItem>
                  </SelectContent>
                </Select>
              )}
            />
          </EmailField>
          <EmailSecretField
            form={form}
            id={fid('mg-key')}
            name="mailgunApiKey"
            kind="mailgun_api_key"
            label={t('emailDelivery.apiKey')}
            providerId={providerId}
            hint={hint}
            required={required}
            isSet={stored?.mailgun_api_key_set}
          />
        </div>
      ) : null}

      {SMTP_BACKENDS.has(backend) ? (
        guided ? (
          <details className="space-y-3">
            <Summary className="text-sm">
              {t('emailDelivery.security.tlsMode')}
            </Summary>
            {security}
          </details>
        ) : (
          security
        )
      ) : null}

      {needsSharedFrom && !guided ? (
        <Alert>
          <AlertDescription>
            {t('emailProviders.panel.needsSender')}{' '}
            <a href="#email-from-address" className="underline">
              {t('emailProviders.panel.needsSenderLink')}
            </a>
          </AlertDescription>
        </Alert>
      ) : null}

      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="submit"
          size={guided ? 'default' : 'sm'}
          className={PRESS}
          disabled={saving}
        >
          {guided
            ? guided.submitLabel
            : saving
              ? t('email.saving')
              : provider
                ? t('emailProviders.panel.save')
                : t('emailProviders.panel.add')}
        </Button>
        {guided ? null : (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            className={PRESS}
            onClick={onClose}
          >
            {t('emailProviders.panel.cancel')}
          </Button>
        )}
        {error ? (
          <Alert variant="destructive" className="min-w-0 flex-1" role="alert">
            <AlertDescription>{error.message}</AlertDescription>
          </Alert>
        ) : null}
      </div>
    </form>
  )
}
