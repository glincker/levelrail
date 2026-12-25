import { useTranslation } from 'react-i18next'
import { ExternalLinkGlassIcon } from '@thesvg/ui-react'
import {
  DOMAIN_VERIFY_URLS,
  isMailboxService,
  rejectedDomain,
  type SenderAdvice,
} from './senderAdvice'
import { SuggestionChip } from './SuggestionChip'
import { EMAIL_RE } from './useEmailSuggestions'

/** SenderAdviceNote says which address to send from and why, with one click alternatives. */
export function SenderAdviceNote({
  advice,
  current,
  onUse,
}: Readonly<{
  advice: SenderAdvice
  current: string
  onUse: (address: string) => void
}>) {
  const { t } = useTranslation('settingsEmail')
  const { service, recommended, domain, subdomain } = advice
  const name = t(`emailPresets.items.${service}.name`)
  const rejected = rejectedDomain(service, current)
  const url = DOMAIN_VERIFY_URLS[service]
  const reason = () => {
    if (isMailboxService(service))
      return t('senderAdvice.mailbox', { service: name })
    if (service === 'smtp') return t('senderAdvice.smtp')
    return domain
      ? t('senderAdvice.domain', { service: name, domain })
      : t('senderAdvice.noDomain', { service: name })
  }
  const choices = [
    ...(recommended ? [recommended] : []),
    ...advice.alternatives,
  ]
  return (
    <div className="space-y-1.5">
      <p className="text-xs text-muted-foreground">
        {reason()}
        {subdomain && domain
          ? ` ${t('senderAdvice.subdomain', { subdomain, domain })}`
          : null}
      </p>
      {choices.length > 0 ? (
        <div className="flex flex-wrap gap-1.5">
          {choices.map((value) => (
            <SuggestionChip
              key={value}
              value={value}
              current={current}
              onUse={onUse}
            />
          ))}
        </div>
      ) : null}
      {rejected ? (
        <p role="status" className="text-xs text-tone-warning">
          {t('senderAdvice.rejected', { service: name, domain: rejected })}
        </p>
      ) : null}
      {url ? (
        <a
          href={url}
          target="_blank"
          rel="noreferrer"
          className="inline-flex items-center gap-1 text-xs underline"
        >
          {t('senderAdvice.verify', { service: name })}
          <ExternalLinkGlassIcon className="size-4.5" aria-hidden="true" />
        </a>
      ) : null}
    </div>
  )
}

/** SenderPreview shows the sender line the way an inbox lists it. */
export function SenderPreview({
  name,
  address,
}: Readonly<{ name: string; address: string }>) {
  const { t } = useTranslation('settingsEmail')
  const email = address.trim()
  if (!EMAIL_RE.test(email)) return null
  const shown = name.trim() || (email.split('@')[0] ?? email)
  return (
    <figure className="space-y-1">
      <figcaption className="text-xs text-muted-foreground">
        {t('senderAdvice.preview')}
      </figcaption>
      <div className="flex items-center gap-3 rounded-lg border border-border bg-muted/40 px-3 py-2">
        <span
          aria-hidden="true"
          className="flex size-8 shrink-0 items-center justify-center rounded-full bg-background text-sm font-semibold"
        >
          {Array.from(shown)[0]?.toLocaleUpperCase()}
        </span>
        <p className="min-w-0 wrap-anywhere">
          <span className="block text-sm font-semibold">{shown}</span>
          <span className="block text-xs text-muted-foreground">{email}</span>
        </p>
      </div>
    </figure>
  )
}

// ref: 6c8d29d613cb
