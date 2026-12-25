import { useTranslation } from 'react-i18next'
import { ArrowRightGlassIcon, ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { GlassTile } from '@/components/ui/glass-tile'
import { PageHero } from '@/components/ui/page-hero'
import { cn } from '@/lib/utils'
import { AccountFacts } from './AccountFacts'
import { ProfileCard } from './ProfileCard'
import {
  ACCOUNT_PASSKEYS_ANCHOR,
  ACCOUNT_PASSWORD_ANCHOR,
} from './UnlinkProviderButton'
import {
  STRENGTH_TEXT,
  STRENGTH_TONE,
  useSignInStrength,
  type Protection,
} from './useSignInStrength'

const ANCHOR: Record<Protection, string> = {
  twoFactor: 'two-factor',
  passkeys: ACCOUNT_PASSKEYS_ANCHOR,
  password: ACCOUNT_PASSWORD_ANCHOR,
}

function SecurityScore() {
  const { t } = useTranslation('settings')
  const { known, done, total, next, strength, left } = useSignInStrength()
  // The card below shows loading and errors; an unknown score would only be noise here.
  if (!known) return null
  return (
    <a
      href={`#${next ? ANCHOR[next.id] : 'sign-in-security'}`}
      className="page-hero-stat group flex items-center gap-3 rounded-element py-2 pr-4 pl-2.5 outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none"
    >
      <GlassTile tone={STRENGTH_TONE[strength]}>
        <ShieldCheckGlassIcon />
      </GlassTile>
      <span className="min-w-0 text-sm">
        <span className={cn('block font-medium', STRENGTH_TEXT[strength])}>
          {t(`accountPage.signIn.strength.${strength}`)}{' '}
          <span className="tabular-nums">
            {done}/{total}
          </span>
        </span>
        <span className="flex items-center gap-1 text-xs text-muted-foreground group-hover:text-foreground">
          {next ? `${t('accountPage.signIn.next')}: ${next.name}` : left}
          <ArrowRightGlassIcon className="size-4 shrink-0" aria-hidden="true" />
        </span>
      </span>
    </a>
  )
}

/** Who is signed in, how safe the account is, and its key numbers. */
export function AccountHero() {
  return (
    <PageHero middle={<SecurityScore />} stats={<AccountFacts />}>
      <ProfileCard />
    </PageHero>
  )
}
