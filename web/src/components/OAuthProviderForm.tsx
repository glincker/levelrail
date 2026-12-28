import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { Controller, useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { CopyGlassIcon } from '@thesvg/ui-react'
import type { OAuthProviderSettings } from '../queries/oauth'
import { useUpdateOAuthProviderSettings } from '../queries/oauth'
import { callbackUrl } from '../lib/oauthProviders'
import { Button } from './ui/button'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from './ui/field'
import { FormSection } from './ui/form-section'
import { Input } from './ui/input'
import { Switch } from './ui/switch'
import { ModalFooter } from './ui/modal-shell'
import { toast } from './ui/toast'
import { useServerBase } from '../lib/serverAddress'

interface SchemaMessages {
  clientId: string
  clientSecret: string
  issuerUrl: string
  instanceUrl: string
  userPoolId: string
  tenantId: string
}

function buildSchema(
  provider: string,
  hasClientSecret: boolean,
  msg: SchemaMessages,
) {
  return z
    .object({
      enabled: z.boolean(),
      clientId: z.string().trim(),
      clientSecret: z.string(),
      allowedEmailDomain: z.string().trim(),
      issuerUrl: z.string().trim(),
      displayName: z.string().trim(),
      tenantId: z.string().trim(),
    })
    .superRefine((data, ctx) => {
      if (!data.enabled) {
        return
      }
      if (!data.clientId) {
        ctx.addIssue({
          code: 'custom',
          message: msg.clientId,
          path: ['clientId'],
        })
      }
      if (!hasClientSecret && !data.clientSecret) {
        ctx.addIssue({
          code: 'custom',
          message: msg.clientSecret,
          path: ['clientSecret'],
        })
      }
      if (
        provider === 'gitlab' &&
        data.issuerUrl &&
        !/^https:\/\//i.test(data.issuerUrl)
      ) {
        ctx.addIssue({
          code: 'custom',
          message: msg.instanceUrl,
          path: ['issuerUrl'],
        })
      }
      if (
        provider === 'cognito' &&
        !/^[a-z]{2}(-[a-z]+)+-\d_[A-Za-z0-9]+$/.test(data.issuerUrl)
      ) {
        ctx.addIssue({
          code: 'custom',
          message: msg.userPoolId,
          path: ['issuerUrl'],
        })
      }
      if (
        provider === 'microsoft' &&
        data.tenantId &&
        !/^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i.test(data.tenantId)
      ) {
        ctx.addIssue({
          code: 'custom',
          message: msg.tenantId,
          path: ['tenantId'],
        })
      }
      if (provider === 'oidc' && !data.issuerUrl) {
        ctx.addIssue({
          code: 'custom',
          message: msg.issuerUrl,
          path: ['issuerUrl'],
        })
      }
    })
}

type FormValues = z.infer<ReturnType<typeof buildSchema>>

// The editable form for one OAuth provider, shown inside the provider's
// setup modal: enable switch, credentials and restrictions sections.
export function OAuthProviderForm({
  settings,
  label,
  guided,
  onDone,
}: {
  settings: OAuthProviderSettings
  label: string
  /** Asks for the credentials alone and turns sign-in on with them. */
  guided?: { submitLabel: string; onSaved: () => void }
  /** Closes the surrounding modal after a save or on cancel. */
  onDone?: () => void
}) {
  const { t } = useTranslation('settings')
  const updateSettings = useUpdateOAuthProviderSettings()
  const isOIDC = settings.provider === 'oidc'
  const isGitLab = settings.provider === 'gitlab'
  const isCognito = settings.provider === 'cognito'
  const isMicrosoft = settings.provider === 'microsoft'
  const { base } = useServerBase()
  const callback = callbackUrl(base, settings.provider)
  const id = (suffix: string) => `${settings.provider}-${suffix}`

  const { control, register, handleSubmit, formState } = useForm<FormValues>({
    resolver: zodResolver(
      buildSchema(settings.provider, settings.has_client_secret, {
        clientId: t('oauthPage.errors.clientId'),
        clientSecret: t('oauthPage.errors.clientSecret'),
        issuerUrl: t('oauthPage.errors.issuerUrl'),
        instanceUrl: t('oauthPage.instanceUrl.invalid'),
        userPoolId: t('oauthPage.userPoolId.invalid'),
        tenantId: t('oauthPage.tenantId.invalid'),
      }),
    ),
    values: {
      enabled: Boolean(guided) || settings.enabled,
      clientId: settings.client_id ?? '',
      clientSecret: '',
      allowedEmailDomain: settings.allowed_email_domain ?? '',
      issuerUrl: settings.issuer_url ?? '',
      displayName: settings.display_name ?? '',
      tenantId: settings.tenant_id ?? '',
    },
    resetOptions: { keepDirtyValues: true },
  })
  const [editRestrict, setEditRestrict] = useState(false)
  const domain = useWatch({ control, name: 'allowedEmailDomain' })

  const onSubmit = handleSubmit((values) => {
    updateSettings.mutate(
      {
        provider: settings.provider,
        req: {
          enabled: values.enabled,
          client_id: values.clientId,
          client_secret: values.clientSecret || undefined,
          allowed_email_domain: values.allowedEmailDomain,
          issuer_url: values.issuerUrl,
          display_name: values.displayName,
          tenant_id: values.tenantId,
        },
      },
      {
        onSuccess: () => {
          toast.add({
            title: t('oauthPage.saved', { provider: label }),
            type: 'success',
          })
          guided?.onSaved()
          onDone?.()
        },
      },
    )
  })

  const copyCallback = () => {
    void copyText(callback, undefined, { title: t('oauthPage.callbackCopied') })
  }

  const credentials = (
    <FieldGroup className="grid gap-4 @xl:grid-cols-2">
      {guided ? null : (
        <Field className="@xl:col-span-2">
          <FieldLabel htmlFor={id('callback')}>
            {t('oauthPage.callbackLabel')}
          </FieldLabel>
          <div className="flex gap-2">
            <Input
              id={id('callback')}
              readOnly
              value={callback}
              className="font-mono"
              onFocus={(e) => {
                e.currentTarget.select()
              }}
            />
            <Button
              type="button"
              variant="outline"
              size="icon"
              aria-label={t('oauthPage.copyCallback')}
              onClick={copyCallback}
            >
              <CopyGlassIcon size="1.4em" aria-hidden="true" />
            </Button>
          </div>
        </Field>
      )}
      {isGitLab ? (
        <Field>
          <FieldLabel htmlFor={id('issuer-url')}>
            {t('oauthPage.instanceUrl.label')}
          </FieldLabel>
          <Input
            id={id('issuer-url')}
            {...register('issuerUrl')}
            placeholder="https://gitlab.example.com"
            className="font-mono"
          />
          <FieldDescription>{t('oauthPage.instanceUrl.hint')}</FieldDescription>
          <FieldError errors={[formState.errors.issuerUrl]} />
        </Field>
      ) : null}
      {isCognito ? (
        <Field>
          <FieldLabel htmlFor={id('issuer-url')}>
            {t('oauthPage.userPoolId.label')}
          </FieldLabel>
          <Input
            id={id('issuer-url')}
            {...register('issuerUrl')}
            placeholder="us-east-1_AbC123"
            className="font-mono"
          />
          <FieldDescription>{t('oauthPage.userPoolId.hint')}</FieldDescription>
          <FieldError errors={[formState.errors.issuerUrl]} />
        </Field>
      ) : null}
      {isMicrosoft ? (
        <Field>
          <FieldLabel htmlFor={id('tenant-id')}>
            {t('oauthPage.tenantId.label')}
          </FieldLabel>
          <Input
            id={id('tenant-id')}
            {...register('tenantId')}
            placeholder="00000000-0000-0000-0000-000000000000"
            className="font-mono"
          />
          <FieldDescription>{t('oauthPage.tenantId.hint')}</FieldDescription>
          <FieldError errors={[formState.errors.tenantId]} />
        </Field>
      ) : null}
      {isOIDC ? (
        <>
          <Field>
            <FieldLabel htmlFor={id('issuer-url')}>
              {t('oauthPage.issuerUrl.label')}
            </FieldLabel>
            <Input
              id={id('issuer-url')}
              {...register('issuerUrl')}
              placeholder="https://idp.example.com"
              className="font-mono"
            />
            <FieldDescription>{t('oauthPage.issuerUrl.hint')}</FieldDescription>
            <FieldError errors={[formState.errors.issuerUrl]} />
          </Field>
          <Field>
            <FieldLabel htmlFor={id('display-name')}>
              {t('oauthPage.displayName.label')}
            </FieldLabel>
            <Input
              id={id('display-name')}
              {...register('displayName')}
              placeholder="Okta"
            />
            <FieldDescription>
              {t('oauthPage.displayName.hint')}
            </FieldDescription>
          </Field>
        </>
      ) : null}
      <Field>
        <FieldLabel htmlFor={id('client-id')}>
          {t('oauthPage.clientId')}
        </FieldLabel>
        <Input
          id={id('client-id')}
          {...register('clientId')}
          className="font-mono"
          autoComplete="off"
        />
        <FieldError errors={[formState.errors.clientId]} />
      </Field>
      <Field>
        <FieldLabel htmlFor={id('client-secret')}>
          {t('oauthPage.clientSecret.label')}
        </FieldLabel>
        <Input
          id={id('client-secret')}
          type="password"
          autoComplete="new-password"
          {...register('clientSecret')}
          placeholder={
            settings.has_client_secret
              ? t('oauthPage.clientSecret.unchanged')
              : ''
          }
        />
        <FieldDescription>
          {settings.has_client_secret
            ? t('oauthPage.clientSecret.stored')
            : t('oauthPage.clientSecret.neverShown')}
        </FieldDescription>
        <FieldError errors={[formState.errors.clientSecret]} />
      </Field>
    </FieldGroup>
  )
  const restrict = (
    <Field>
      <FieldLabel htmlFor={id('domain')}>
        {t('oauthPage.restrict.label')}
      </FieldLabel>
      <Input
        id={id('domain')}
        {...register('allowedEmailDomain')}
        placeholder="example.com"
      />
    </Field>
  )

  if (guided)
    return (
      <form
        onSubmit={(e) => {
          void onSubmit(e)
        }}
        className="@container space-y-4"
      >
        {credentials}
        <div className="space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="min-w-0 text-sm">
              <p className="font-medium">{t('oauthPage.restrict.title')}</p>
              <p className="break-words text-muted-foreground">
                {domain
                  ? t('oauthPage.restrict.current', { domain })
                  : t('oauthPage.restrict.any')}
              </p>
            </div>
            <Button
              type="button"
              size="sm"
              variant="outline"
              aria-expanded={editRestrict}
              onClick={() => {
                setEditRestrict((v) => !v)
              }}
            >
              {t('oauthPage.restrict.edit')}
            </Button>
          </div>
          {editRestrict ? restrict : null}
        </div>
        {updateSettings.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {updateSettings.error.message}
          </p>
        ) : null}
        <Button type="submit" disabled={updateSettings.isPending}>
          {guided.submitLabel}
        </Button>
      </form>
    )

  return (
    <form
      onSubmit={(e) => {
        void onSubmit(e)
      }}
      className="@container space-y-2"
    >
      <div className="flex items-center justify-between gap-3 pb-2">
        <FieldLabel htmlFor={id('enabled')} className="text-sm font-normal">
          {t('oauthPage.enable')}
        </FieldLabel>
        <Controller
          control={control}
          name="enabled"
          render={({ field }) => (
            <Switch
              id={id('enabled')}
              checked={field.value}
              onCheckedChange={field.onChange}
            />
          )}
        />
      </div>
      <FormSection
        className="lg:grid-cols-1"
        title={t('oauthPage.credentials.title')}
        description={t('oauthPage.credentials.description', {
          provider: label,
        })}
        error={
          updateSettings.isError ? updateSettings.error.message : undefined
        }
      >
        {credentials}
      </FormSection>

      <FormSection
        className="lg:grid-cols-1"
        title={t('oauthPage.restrict.title')}
        description={t('oauthPage.restrict.description')}
      >
        {restrict}
      </FormSection>

      <ModalFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          {t('confirmDialog.cancel', { ns: 'common' })}
        </Button>
        <Button
          type="submit"
          disabled={!formState.isDirty || updateSettings.isPending}
        >
          {updateSettings.isPending
            ? t('foundation.saveBar.saving', { ns: 'common' })
            : t('foundation.saveBar.save', { ns: 'common' })}
        </Button>
      </ModalFooter>
    </form>
  )
}
