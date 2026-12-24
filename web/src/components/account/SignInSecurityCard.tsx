import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { GlassTile, type GlassTileTone } from '@/components/ui/glass-tile'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'
import { PasswordRow } from '../ChangePasswordCard'
import { PasskeysRow } from '../PasskeysCard'
import { TwoFactorRow } from '../security/TwoFactorCard'
import { SegmentMeter } from './AccountCardStates'
import { LinkedProvidersRow } from './AccountConnectionsCards'
import { EmailRow } from './EmailChangeCard'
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

const PANEL: Record<GlassTileTone, string> = {
  accent: 'from-tone-accent-soft',
  success: 'from-tone-success-soft',
  warning: 'from-tone-warning-soft',
  danger: 'from-tone-danger-soft',
  muted: 'from-muted',
}

/** Keeps one element per row, so turning a protection on never remounts its open dialog. */
function ProtectionSlot({
  id,
  next,
  children,
}: {
  id: Protection
  next: Protection | undefined
  children: ReactNode
}) {
  const { t } = useTranslation('settings')
  const active = id === next
  return (
    <div
      className={cn(
        'py-3',
        active &&
          'my-1 rounded-lg bg-state-selected px-3 ring-1 ring-state-selected-border [&_[data-slot=security-actions]>button]:border-transparent [&_[data-slot=security-actions]>button]:bg-(--glinr-accent-solid) [&_[data-slot=security-actions]>button:hover]:bg-(--glinr-accent-solid-hover) [&_[data-slot=security-actions]>button]:text-(--glinr-accent-ink)',
      )}
    >
      {active ? (
        <p className="mb-2.5 flex flex-wrap items-center gap-2 text-xs text-foreground">
          <Badge variant="accent">{t('accountPage.signIn.next')}</Badge>
          {t(`accountPage.signIn.nextReason.${id}`)}
        </p>
      ) : null}
      {children}
    </div>
  )
}

/** Sign-in methods ordered by how much they protect, with the next one worth turning on marked. */
export function SignInSecurityCard() {
  const { t } = useTranslation('settings')
  const { pending, known, done, total, next, strength, left } =
    useSignInStrength()
  const tone = STRENGTH_TONE[strength]

  return (
    <Card id="sign-in-security" className="scroll-mt-24">
      <CardHeader>
        <div
          className={cn(
            'flex items-center gap-4 rounded-element bg-linear-to-r to-transparent p-3',
            PANEL[tone],
          )}
        >
          <GlassTile tone={tone} size="lg">
            <ShieldCheckGlassIcon />
          </GlassTile>
          <div className="min-w-0 flex-1 space-y-1.5">
            <div className="flex flex-wrap items-baseline justify-between gap-x-3">
              <CardTitle>{t('accountPage.signIn.title')}</CardTitle>
              {pending ? null : (
                <span
                  className={cn('text-sm font-medium', STRENGTH_TEXT[strength])}
                >
                  {t(`accountPage.signIn.strength.${strength}`)}
                </span>
              )}
            </div>
            {pending ? (
              <Skeleton className="h-2 w-full" />
            ) : known ? (
              <>
                <SegmentMeter
                  value={done}
                  total={total}
                  tone={tone}
                  label={t('accountPage.signIn.score', {
                    done,
                    total,
                  })}
                  className="h-2"
                />
                <CardDescription className="flex justify-between gap-3 text-xs">
                  <span className="min-w-0">{left}</span>
                  <span aria-hidden="true" className="tabular-nums">
                    {done}/{total}
                  </span>
                </CardDescription>
              </>
            ) : null}
          </div>
        </div>
      </CardHeader>
      <CardContent className="divide-y divide-border *:last:pb-0">
        <ProtectionSlot id="twoFactor" next={next?.id}>
          <TwoFactorRow id="two-factor" />
        </ProtectionSlot>
        <ProtectionSlot id="passkeys" next={next?.id}>
          <PasskeysRow id={ACCOUNT_PASSKEYS_ANCHOR} />
        </ProtectionSlot>
        <ProtectionSlot id="password" next={next?.id}>
          <PasswordRow id={ACCOUNT_PASSWORD_ANCHOR} />
        </ProtectionSlot>
        <div className="py-3">
          <EmailRow />
        </div>
        <div className="py-3">
          <LinkedProvidersRow />
        </div>
      </CardContent>
    </Card>
  )
}
