import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import type { GlassTileTone } from '@/components/ui/glass-tile'
import { passkeyBlock } from '@/lib/passkeyHost'
import {
  isPasskeySupported,
  passkeysQueryOptions,
} from '../../queries/passkeys'
import { useSession } from '../../queries/security'
import { loginOptionsQueryOptions } from '../../queries/signIn'
import { twoFactorStatusQueryOptions } from '../../queries/twoFactor'

export type Protection = 'twoFactor' | 'passkeys' | 'password'
export type Strength = 'basic' | 'good' | 'strong' | 'unknown'

export const STRENGTH_TONE: Record<Strength, GlassTileTone> = {
  basic: 'warning',
  good: 'accent',
  strong: 'success',
  unknown: 'muted',
}

export const STRENGTH_TEXT: Record<Strength, string> = {
  basic: 'text-tone-warning',
  good: 'text-tone-accent',
  strong: 'text-tone-success',
  unknown: 'text-muted-foreground',
}

/** How well this account is protected, and the next protection worth turning on. */
export function useSignInStrength() {
  const { t, i18n } = useTranslation('settings')
  const { t: tp } = useTranslation('passkeys')
  const { data: session } = useSession()
  const twoFactorQ = useQuery(twoFactorStatusQueryOptions())
  const passkeysQ = useQuery(passkeysQueryOptions())
  const optionsQ = useQuery(loginOptionsQueryOptions())
  const twoFactor = twoFactorQ.data
  const options = optionsQ.data
  const passkeyReady =
    options !== undefined &&
    isPasskeySupported() &&
    passkeyBlock(options, window.location.hostname, window.isSecureContext) ===
      null

  // A protection this server or browser cannot offer is not held against the user.
  const checks: {
    id: Protection
    name: string
    on: boolean
    offered: boolean
  }[] = [
    {
      id: 'twoFactor',
      name: t('accountPage.twoFactor.title'),
      on: twoFactor?.enabled === true,
      offered: twoFactor !== undefined && twoFactor.available !== false,
    },
    {
      id: 'passkeys',
      name: tp('card.title'),
      on: (passkeysQ.data?.length ?? 0) > 0,
      offered: passkeyReady,
    },
    {
      id: 'password',
      name: t('accountPage.signIn.password'),
      on: session.has_password,
      offered: true,
    },
  ]
  const queries = [twoFactorQ, passkeysQ, optionsQ]
  // A failed read must not pass for full protection.
  const known = queries.every((q) => q.data !== undefined)
  const counted = checks.filter((c) => c.on || c.offered)
  const next = counted.find((c) => !c.on)
  const strength: Strength = !known
    ? 'unknown'
    : next === undefined
      ? 'strong'
      : counted.some((c) => c.on && c.id !== 'password')
        ? 'good'
        : 'basic'
  // Once everything offered is on, name what this server could still unlock.
  const missing = checks.filter((c) => !c.on && (c.offered || !next))
  const left =
    missing.length === 0
      ? t('accountPage.signIn.left.none')
      : t(`accountPage.signIn.left.${next ? 'todo' : 'optional'}`, {
          items: new Intl.ListFormat(i18n.language).format(
            missing.map((c) => c.name),
          ),
        })
  return {
    pending: queries.some((q) => q.isPending),
    known,
    done: counted.filter((c) => c.on).length,
    total: counted.length,
    next,
    strength,
    left,
  }
}
