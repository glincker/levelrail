import { useEffect, useState } from 'react'
import { useNavigate, useRouterState } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { cn } from '@/lib/utils'
import { BrandIcon } from '../BrandIcon'
import { BrandMarkGlyph } from '../BrandMarkGlyph'
import { useBrand } from '../../hooks/useBrand'
import { useAuthUsername } from '../../hooks/useAuthUsername'
import { usePrefersReducedMotion } from '../../hooks/usePrefersReducedMotion'
import {
  useMeOnboarding,
  useOnboardingCardShown,
} from '../../queries/meOnboarding'
import { passkeysQueryOptions } from '../../queries/passkeys'
import { sessionQueryOptions } from '../../queries/security'
import { twoFactorStatusQueryOptions } from '../../queries/twoFactor'
import { readRemindUntil, writeRemindUntil } from './twoFactorNudgeStore'

// Fake codes: decorative only, never derived from a real secret.
const EXAMPLE_CODES = [
  ['284 913', '605 177', '931 402'],
  ['517 360', '872 044', '146 859'],
  ['039 725', '418 296', '760 531'],
]
const WINDOW_SECONDS = 30
const RING_RADIUS = 9
const RING_LENGTH = 2 * Math.PI * RING_RADIUS

// Prompt only on a bare landing page, so it never covers what a deep link or guide step opened.
// Advisory only: enforced two-factor policy is applied by the server.
const LANDING_URLS = ['/', '/apps']

function otherDialogOpen(): boolean {
  return (
    document.querySelector(
      '[role="dialog"]:not([data-two-factor-nudge]), [role="alertdialog"]',
    ) !== null
  )
}

function CountdownRing({ remaining }: { remaining: number }) {
  const offset = RING_LENGTH * (1 - remaining / WINDOW_SECONDS)
  return (
    <svg viewBox="0 0 24 24" className="size-6 -rotate-90" aria-hidden="true">
      <circle
        cx="12"
        cy="12"
        r={RING_RADIUS}
        fill="none"
        strokeWidth="2.5"
        className="stroke-muted"
      />
      <circle
        cx="12"
        cy="12"
        r={RING_RADIUS}
        fill="none"
        strokeWidth="2.5"
        strokeLinecap="round"
        strokeDasharray={RING_LENGTH}
        strokeDashoffset={offset}
        className="stroke-primary"
      />
    </svg>
  )
}

const VIEW_SECONDS = 6
const EXAMPLE_BRANDS = ['google', 'levelrail', 'github'] as const

function ExampleTile({ brand }: { brand: (typeof EXAMPLE_BRANDS)[number] }) {
  return (
    <span
      aria-hidden="true"
      className="flex size-7 shrink-0 items-center justify-center overflow-hidden rounded-md border bg-card p-1 text-xs font-semibold"
    >
      {brand === 'levelrail' ? (
        <BrandMarkGlyph />
      ) : (
        <BrandIcon name={brand} className="size-full" />
      )}
    </span>
  )
}

function ExampleCodes({
  remaining,
  step,
}: {
  remaining: number
  step: number
}) {
  const { t } = useTranslation('twoFactorNudge')
  const brand = useBrand()
  const codes = EXAMPLE_CODES[step % EXAMPLE_CODES.length]
  return (
    <ul aria-label={t('preview.label')} className="divide-y divide-border">
      {EXAMPLE_BRANDS.map((key, i) => (
        <li
          key={key}
          className={cn(
            'flex items-center gap-3 px-3 py-2',
            i === 1 ? 'bg-muted/60' : 'opacity-60',
          )}
        >
          <ExampleTile brand={key} />
          <span className="min-w-0 flex-1">
            <span className="block truncate text-xs text-muted-foreground">
              {key === 'levelrail'
                ? brand.Name || t('preview.account.levelrail')
                : t(`preview.account.${key}`)}
            </span>
            <span className="block font-mono text-xl tracking-wider tabular-nums">
              {codes?.[i]}
            </span>
          </span>
          {i === 1 ? <CountdownRing remaining={remaining} /> : null}
        </li>
      ))}
    </ul>
  )
}

function InfoRows() {
  const { t } = useTranslation('twoFactorNudge')
  return (
    <ul className="space-y-2">
      <li className="flex items-start gap-3 rounded-lg border px-3 py-2.5">
        <span
          aria-hidden="true"
          className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-muted text-muted-foreground"
        >
          <ShieldCheckGlassIcon size="1.3em" />
        </span>
        <span className="min-w-0">
          <span className="block text-sm font-medium">
            {t('rows.second.title')}
          </span>
          <span className="block text-xs text-muted-foreground">
            {t('rows.second.body')}
          </span>
        </span>
      </li>
      <li className="flex items-start gap-3 rounded-lg border px-3 py-2.5">
        <span
          aria-hidden="true"
          className="flex size-8 shrink-0 items-center justify-center gap-0.5 rounded-lg bg-muted"
        >
          <BrandIcon name="onepassword" className="size-4" />
          <BrandIcon name="google" className="size-4" />
        </span>
        <span className="min-w-0">
          <span className="block text-sm font-medium">
            {t('rows.app.title')}
          </span>
          <span className="block text-xs text-muted-foreground">
            {t('rows.app.body')}
          </span>
        </span>
      </li>
    </ul>
  )
}

// Crossfades the two bodies in a fixed-height stack; static (rows only) under reduced motion.
function NudgeBody() {
  const reduced = usePrefersReducedMotion()
  const [tick, setTick] = useState(0)

  useEffect(() => {
    if (reduced) return undefined
    const id = window.setInterval(() => setTick((n) => n + 1), 1000)
    return () => window.clearInterval(id)
  }, [reduced])

  const step = reduced ? 0 : Math.floor(tick / WINDOW_SECONDS)
  const remaining = reduced
    ? WINDOW_SECONDS
    : WINDOW_SECONDS - (tick % WINDOW_SECONDS)
  const showCodes = !reduced && Math.floor(tick / VIEW_SECONDS) % 2 === 1
  const layer =
    'col-start-1 row-start-1 motion-safe:transition-opacity motion-safe:duration-500'
  return (
    <div className="grid shrink-0 rounded-lg">
      <div className={cn(layer, showCodes && 'invisible opacity-0')}>
        <InfoRows />
      </div>
      <div
        className={cn(
          layer,
          'rounded-lg border',
          !showCodes && 'invisible opacity-0',
        )}
      >
        <ExampleCodes remaining={remaining} step={step} />
      </div>
    </div>
  )
}

export function TwoFactorNudgeDialog({
  open,
  onRemind,
  onSetup,
}: {
  open: boolean
  onRemind: () => void
  onSetup: () => void
}) {
  const { t } = useTranslation('twoFactorNudge')
  return (
    <ModalShell
      open={open}
      onOpenChange={(next, details) => {
        if (next) return
        // A stray click or a focus change (password manager, another window) must not
        // silently snooze the prompt for a day. Only a deliberate dismissal counts.
        if (
          details.reason === 'outside-press' ||
          details.reason === 'focus-out'
        ) {
          details.cancel()
          return
        }
        // Escape and the close button count as "remind me later".
        onRemind()
      }}
      size="md"
      focusBody
    >
      <div className="grid gap-4" data-two-factor-nudge="">
        <span
          aria-hidden="true"
          className="pointer-events-none absolute inset-x-0 top-0 h-36 rounded-t-container bg-gradient-to-b from-amber-400/25 to-transparent"
        />
        <ModalHeader>
          <span className="relative">
            <span
              aria-hidden="true"
              className="flex size-14 items-center justify-center overflow-hidden rounded-full border bg-card p-2.5 text-lg font-semibold shadow-sm"
            >
              <BrandMarkGlyph />
            </span>
            <span
              aria-hidden="true"
              className="absolute -right-1 -bottom-1 flex size-6 items-center justify-center rounded-full bg-amber-500 text-white ring-2 ring-popover"
            >
              <TriangleAlertGlassIcon size="1.1em" />
            </span>
          </span>
          <DialogTitle>{t('title')}</DialogTitle>
        </ModalHeader>
        <NudgeBody />
        <p className="text-center text-xs text-muted-foreground">
          {t('future')}
        </p>
        <ModalFooter>
          <Button type="button" className="w-full" onClick={onSetup}>
            {t('setup')}
          </Button>
          <Button
            type="button"
            variant="ghost"
            className="w-full text-muted-foreground"
            onClick={onRemind}
          >
            {t('remind')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

// Nudges a signed-in account with no authenticator app and no passkey toward 2FA setup.
// The status query reports `available` so instances that cannot enroll TOTP never see it.
export default function TwoFactorNudge() {
  const username = useAuthUsername()
  const navigate = useNavigate()
  // One string so a query or hash (which opens dialogs and sections) also defers the prompt.
  const url = useRouterState({
    select: ({ location }) =>
      `${location.pathname}${location.searchStr}${location.hash ? `#${location.hash}` : ''}`,
  })
  const [snoozed, setSnoozed] = useState(
    () => (username ? readRemindUntil(username) : 0) > Date.now(),
  )
  const landing = LANDING_URLS.includes(url)
  const onboarding = useMeOnboarding()
  const onboardingShown = useOnboardingCardShown()
  const eligible = Boolean(username) && !snoozed && landing

  const session = useQuery({ ...sessionQueryOptions(), enabled: eligible })
  const status = useQuery({
    ...twoFactorStatusQueryOptions(),
    enabled: eligible,
  })
  const passkeys = useQuery({ ...passkeysQueryOptions(), enabled: eligible })

  // Never decide before every input settled, or a late answer would flash the dialog.
  const settled = !onboarding.isPending
  const gained =
    status.data?.enabled === true || (passkeys.data?.length ?? 0) > 0
  const needsNudge =
    eligible &&
    settled &&
    !onboardingShown &&
    // A password-less account signs in through an external provider that owns its own MFA.
    session.data?.has_password === true &&
    status.data?.available === true &&
    !status.data.enabled &&
    passkeys.data !== undefined &&
    passkeys.data.length === 0

  const [otherOpen, setOtherOpen] = useState(true)
  useEffect(() => {
    if (!eligible) return undefined
    // Portaled dialogs are direct children of body, so no subtree is needed.
    const observer = new MutationObserver(() => setOtherOpen(otherDialogOpen()))
    observer.observe(document.body, { childList: true })
    // A microtask keeps the first read out of the effect body's synchronous path.
    queueMicrotask(() => setOtherOpen(otherDialogOpen()))
    return () => observer.disconnect()
  }, [eligible, url])

  // Once shown, only a deliberate action or a gained factor may close it.
  const [latched, setLatched] = useState(false)
  if (!latched && needsNudge && !otherOpen) setLatched(true)

  if (!username) return null

  function remind() {
    if (!username) return
    writeRemindUntil(username)
    setSnoozed(true)
    setLatched(false)
  }

  return (
    <TwoFactorNudgeDialog
      open={latched && !snoozed && !gained}
      onRemind={remind}
      onSetup={() => {
        remind()
        void navigate({ to: '/settings/account', hash: 'two-factor' })
      }}
    />
  )
}
