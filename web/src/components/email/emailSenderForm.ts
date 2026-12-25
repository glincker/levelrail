import { z } from 'zod'
import type { EmailSettings } from '../../queries/emailSettings'
import { EMAIL_RE } from './useEmailSuggestions'

const optionalEmail = z
  .string()
  .trim()
  .refine((v) => v === '' || EMAIL_RE.test(v), 'validation.emailInvalid')

export const emailSenderSchema = z.object({
  fromName: z.string().trim(),
  fromAddress: optionalEmail,
  replyTo: optionalEmail,
  envelopeFrom: optionalEmail,
  sendsPerMinute: z.coerce.number().int().min(0),
  sendsPerDay: z.coerce.number().int().min(0),
})
export type EmailSenderInput = z.input<typeof emailSenderSchema>
export type EmailSenderOutput = z.output<typeof emailSenderSchema>

export function toSenderValues(s: EmailSettings): EmailSenderInput {
  return {
    fromName: s.from_name ?? '',
    fromAddress: s.from_address ?? '',
    replyTo: s.reply_to ?? '',
    envelopeFrom: s.envelope_from ?? '',
    sendsPerMinute: s.sends_per_minute ?? 0,
    sendsPerDay: s.sends_per_day ?? 0,
  }
}

/** withSender puts the sender form into the stored settings, leaving the rest as it was. */
export function withSender(
  settings: EmailSettings,
  v: EmailSenderOutput,
): EmailSettings {
  return {
    ...settings,
    from_name: v.fromName,
    from_address: v.fromAddress,
    reply_to: v.replyTo,
    envelope_from: v.envelopeFrom,
    sends_per_minute: v.sendsPerMinute,
    sends_per_day: v.sendsPerDay,
  }
}

// ref: 1b6048b6dbc0
