import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { SendGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { Summary } from '@/components/ui/summary'
import { useAppForm } from '../../hooks/useAppForm'
import {
  providerByRole,
  useCreateEmailProvider,
  useEmailProviders,
  useUpdateEmailProvider,
  type EmailProvider,
} from '../../queries/emailProviders'
import {
  useEmailSettings,
  useSendTestEmail,
  useUpdateEmailSettings,
  type EmailSettings,
} from '../../queries/emailSettings'
import { sessionQueryOptions } from '../../queries/security'
import { EmailField } from '../email/EmailField'
import { EmailProviderPanel } from '../email/EmailProviderPanel'
import { SMTP_BACKENDS, providerFromAddress } from '../email/emailProviderForm'
import {
  EMAIL_PROVIDER_PRESETS,
  type EmailProviderPreset,
} from '../email/emailProviderPresets'
import { providerById } from '../email/emailProviders'
import {
  emailSenderSchema,
  toSenderValues,
  withSender,
  type EmailSenderInput,
  type EmailSenderOutput,
} from '../email/emailSenderForm'
import { EmailTestOutcome } from '../email/EmailTestOutcome'
import { ProviderMark } from '../email/ProviderMark'
import { SenderAdviceNote, SenderPreview } from '../email/SenderAdviceNote'
import { useSenderAdvice } from '../email/senderAdvice'
import { SuggestionChip } from '../email/SuggestionChip'
import { EMAIL_RE, useEmailSuggestions } from '../email/useEmailSuggestions'
import { LogoTiles } from './LogoTiles'
import { ConnectedRow, MiniWizard } from './MiniWizard'

const STAGES = ['provider', 'credential', 'sender', 'test'] as const
type Stage = (typeof STAGES)[number]

const SUGGESTED = 'resend'

// One tile for both ways into Amazon SES; the next question picks between them.
const SES_WAYS = ['ses', 'ses_smtp'] as const
const TILES = EMAIL_PROVIDER_PRESETS.filter((p) => p.id !== 'ses_smtp')

function SenderForm({
  settings,
  provider,
  saving,
  error,
  onSave,
}: {
  settings: EmailSettings
  provider: EmailProvider | undefined
  saving: boolean
  error?: string
  onSave: (values: EmailSenderOutput) => void
}) {
  const { t } = useTranslation(['settingsEmail', 'onboarding'])
  const suggested = useEmailSuggestions()
  const stored = toSenderValues(settings)
  const advice = useSenderAdvice(provider)
  const smtpBased = SMTP_BACKENDS.has(provider?.backend ?? 'resend')
  const form = useAppForm<EmailSenderInput, EmailSenderOutput>(
    emailSenderSchema,
    {
      values: {
        ...stored,
        fromName: stored.fromName || (suggested.fromName ?? ''),
        fromAddress: stored.fromAddress || (advice?.recommended ?? ''),
        replyTo: stored.replyTo || (suggested.replyTo ?? ''),
      },
      resetOptions: { keepDirtyValues: true },
    },
  )
  const { register, formState, setError, setValue, watch } = form
  const err = formState.errors
  const fromName = watch('fromName') ?? ''
  const fromAddress = watch('fromAddress') ?? ''
  const fill = (name: 'fromName' | 'fromAddress', value: string) => {
    setValue(name, value, { shouldDirty: true, shouldValidate: true })
  }
  const submit = form.handleSubmit((v) => {
    if (!v.fromAddress) {
      setError('fromAddress', { message: 'validation.fromRequired' })
      return
    }
    onSave(v)
  })
  return (
    <form
      noValidate
      className="space-y-4"
      aria-label={t('emailDelivery.sender.title')}
      onSubmit={(e) => void submit(e)}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <EmailField
          id="onboarding-from-name"
          label={t('emailDelivery.sender.fromName')}
          trailing={
            <SuggestionChip
              value={suggested.fromName}
              current={fromName}
              onUse={(v) => fill('fromName', v)}
            />
          }
        >
          <Input id="onboarding-from-name" {...register('fromName')} />
        </EmailField>
        <EmailField
          id="onboarding-from-address"
          label={t('emailDelivery.sender.fromAddress')}
          error={err.fromAddress}
          trailing={
            advice ? (
              <SenderAdviceNote
                advice={advice}
                current={fromAddress}
                onUse={(v) => fill('fromAddress', v)}
              />
            ) : null
          }
        >
          <Input
            id="onboarding-from-address"
            type="email"
            aria-invalid={Boolean(err.fromAddress)}
            placeholder={t('emailSender.fromPlaceholder')}
            {...register('fromAddress')}
          />
        </EmailField>
      </div>
      <SenderPreview name={fromName} address={fromAddress} />
      {/* A hidden mistake would block saving without a reason. */}
      <details open={err.replyTo || err.envelopeFrom ? true : undefined}>
        <Summary className="text-sm">{t('onboarding:wizard.advanced')}</Summary>
        <div className="grid gap-4 pt-3 sm:grid-cols-2">
          <EmailField
            id="onboarding-reply-to"
            label={t('emailDelivery.sender.replyTo')}
            error={err.replyTo}
          >
            <Input
              id="onboarding-reply-to"
              type="email"
              aria-invalid={Boolean(err.replyTo)}
              placeholder={t('emailSender.optional')}
              {...register('replyTo')}
            />
          </EmailField>
          {smtpBased ? (
            <EmailField
              id="onboarding-envelope-from"
              label={t('emailDelivery.sender.envelopeFrom')}
              error={err.envelopeFrom}
            >
              <Input
                id="onboarding-envelope-from"
                type="email"
                aria-invalid={Boolean(err.envelopeFrom)}
                placeholder={t('emailSender.envelopePlaceholder')}
                {...register('envelopeFrom')}
              />
            </EmailField>
          ) : null}
          <EmailField
            id="onboarding-per-minute"
            label={t('emailDelivery.limits.perMinute')}
          >
            <Input
              id="onboarding-per-minute"
              type="number"
              min={0}
              {...register('sendsPerMinute')}
            />
          </EmailField>
          <EmailField
            id="onboarding-per-day"
            label={t('emailDelivery.limits.perDay')}
          >
            <Input
              id="onboarding-per-day"
              type="number"
              min={0}
              {...register('sendsPerDay')}
            />
          </EmailField>
        </div>
      </details>
      {error ? (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      ) : null}
      <Button type="submit" disabled={saving}>
        {saving ? t('email.saving') : t('onboarding:wizard.saveNext')}
      </Button>
    </form>
  )
}

function TestSend({
  provider,
  from,
  onFix,
}: {
  provider: EmailProvider
  from: string
  onFix: () => void
}) {
  const { t } = useTranslation(['settingsEmail', 'onboarding'])
  const account = useQuery(sessionQueryOptions()).data?.username ?? ''
  const [typed, setTyped] = useState<string | null>(null)
  const to = typed ?? (EMAIL_RE.test(account) ? account : '')
  const test = useSendTestEmail()
  const label = t(`emailDelivery.providers.${provider.backend}`)
  return (
    <div className="space-y-4">
      <ConnectedRow
        mark={
          <ProviderMark
            logoId={providerById(provider.backend)?.logoId}
            label={label}
            generic={provider.backend === 'smtp'}
          />
        }
        name={provider.name || label}
        detail={from}
      >
        <Button type="button" size="sm" variant="outline" onClick={onFix}>
          {t('onboarding:email.change')}
        </Button>
      </ConnectedRow>
      <form
        className="flex flex-wrap gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          test.mutate({ to: to.trim(), providerId: provider.id })
        }}
      >
        <Input
          type="email"
          className="min-w-0 flex-1 basis-60"
          aria-label={t('onboarding:email.to')}
          placeholder={t('emailDelivery.test.placeholder')}
          value={to}
          onChange={(e) => setTyped(e.target.value)}
        />
        <Button
          type="submit"
          disabled={test.isPending || !EMAIL_RE.test(to.trim())}
        >
          <SendGlassIcon aria-hidden="true" />
          {test.isPending
            ? t('emailDelivery.test.sending')
            : t('emailDelivery.test.send')}
        </Button>
      </form>
      <EmailTestOutcome
        data={test.data}
        error={test.error}
        backend={provider.backend}
      />
    </div>
  )
}

function EmailWizard({
  settings,
  primary,
}: {
  settings: EmailSettings
  primary: EmailProvider | undefined
}) {
  const { t } = useTranslation(['onboarding', 'settingsEmail'])
  const [stage, setStage] = useState<Stage>(primary ? 'test' : 'provider')
  const [preset, setPreset] = useState<EmailProviderPreset>()
  // The server refuses a provider without a sender, so the credential waits here for it.
  const [draft, setDraft] = useState<EmailProvider>()
  const [saved, setSaved] = useState<EmailProvider>()
  const saveSettings = useUpdateEmailSettings()
  const create = useCreateEmailProvider()
  const update = useUpdateEmailProvider()
  const current = primary ?? saved
  const from = settings.from_address ?? ''
  const index = STAGES.indexOf(stage)
  const error = saveSettings.error ?? create.error ?? update.error

  const save = async (values: EmailSenderOutput) => {
    saveSettings.reset()
    create.reset()
    update.reset()
    try {
      await saveSettings.mutateAsync(withSender(settings, values))
      if (draft)
        setSaved(
          current?.id
            ? await update.mutateAsync({
                ...draft,
                id: current.id,
                enabled: current.enabled,
              })
            : await create.mutateAsync(draft),
        )
    } catch {
      // Each mutation keeps its error, which the form shows.
      return
    }
    setDraft(undefined)
    setPreset(undefined)
    setStage('test')
  }

  return (
    <MiniWizard
      title={t(`email.${stage}`)}
      hint={stage === 'provider' ? t('email.providerHint') : undefined}
      index={index}
      count={STAGES.length}
      onBack={
        index > 0 ? () => setStage(STAGES[index - 1] ?? 'provider') : undefined
      }
    >
      {stage === 'provider' ? (
        <LogoTiles
          label={t('email.provider')}
          onPick={(id) => {
            const next = EMAIL_PROVIDER_PRESETS.find((p) => p.id === id)
            if (next?.id !== preset?.id) setDraft(undefined)
            setPreset(next)
            setStage('credential')
          }}
          tiles={TILES.map((p) => {
            const name =
              p.id === 'ses' || p.id === 'gmail' || p.id === 'smtp'
                ? t(`email.short.${p.id}`)
                : t(`settingsEmail:emailPresets.items.${p.id}.name`)
            return {
              id: p.id,
              name,
              hint: p.id === 'gmail' ? t('email.short.gmailHint') : undefined,
              suggested: p.id === SUGGESTED,
              mark: (
                <ProviderMark
                  logoId={p.logoId}
                  label={name}
                  generic={p.id === 'smtp'}
                  large
                />
              ),
            }
          })}
        />
      ) : null}
      {(stage === 'credential' || stage === 'sender') && (preset || current) ? (
        // Stays mounted behind the sender question, so going back keeps what was typed.
        <div hidden={stage !== 'credential'} className="space-y-4">
          {preset && SES_WAYS.some((id) => id === preset.id) ? (
            <div
              role="group"
              aria-label={t('email.short.ses')}
              className="flex flex-wrap gap-2"
            >
              {SES_WAYS.map((id) => (
                <Button
                  key={id}
                  type="button"
                  size="sm"
                  variant={preset.id === id ? 'secondary' : 'outline'}
                  aria-pressed={preset.id === id}
                  onClick={() => {
                    setDraft(undefined)
                    setPreset(EMAIL_PROVIDER_PRESETS.find((p) => p.id === id))
                  }}
                >
                  {t(`email.way.${id}`)}
                </Button>
              ))}
            </div>
          ) : null}
          <EmailProviderPanel
            key={preset?.id ?? current?.id}
            provider={preset ? undefined : current}
            preset={preset}
            role="primary"
            sharedFrom={from}
            sesRegions={settings.ses_regions ?? []}
            guided={{
              submitLabel: t('wizard.next'),
              onSubmit: (payload) => {
                setDraft(payload)
                setStage('sender')
              },
            }}
          />
        </div>
      ) : null}
      {stage === 'sender' ? (
        <SenderForm
          settings={settings}
          provider={draft ?? current}
          saving={
            saveSettings.isPending || create.isPending || update.isPending
          }
          error={error?.message}
          onSave={(values) => void save(values)}
        />
      ) : null}
      {stage === 'test' && current ? (
        <TestSend
          provider={current}
          from={providerFromAddress(current, from)}
          onFix={() => setStage('credential')}
        />
      ) : null}
    </MiniWizard>
  )
}

/** EmailStep sets up outgoing mail one question at a time and ends with a real message. */
export default function EmailStep() {
  const { t } = useTranslation(['settingsEmail', 'onboarding'])
  const { data: settings } = useEmailSettings()
  const providers = useEmailProviders()
  if (providers.isPending)
    return <Skeleton aria-hidden="true" className="h-48 w-full rounded-2xl" />
  if (providers.isError)
    return (
      <div
        role="alert"
        className="flex flex-wrap items-center justify-between gap-3 rounded-2xl bg-tone-warning-soft px-4 py-3"
      >
        <p className="text-base">
          {t('emailProviders.loadError', { message: providers.error.message })}
        </p>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => void providers.refetch()}
        >
          {t('onboarding:errors.retry')}
        </Button>
      </div>
    )
  return (
    <EmailWizard
      settings={settings}
      primary={providerByRole(providers.data, 'primary')}
    />
  )
}

// ref: 491e98643947
