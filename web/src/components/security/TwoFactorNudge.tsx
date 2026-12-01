import { useEffect, useState } from 'react'
import { useNavigate, useRouterState } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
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
const EXAMPLE_LABEL_KEYS = ['one', 'two', 'three'] as const
const WINDOW_SECONDS = 30
const RING_RADIUS = 9
const RING_LENGTH = 2 * Math.PI * RING_RADIUS

// Routes where a prompt would get in the way of signing in or first setup.
const QUIET_PATHS = ['/login', '/onboarding', '/setup', '/reset-password']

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

function ExampleCodes() {
  const { t } = useTranslation('twoFactorNudge')
  const reduced = usePrefersReducedMotion()
  const [tick, setTick] = useState(0)

  useEffect(() => {
    if (reduced) return undefined
    const id = window.setInterval(() => setTick((n) => n + 1), 1000)
    return () => window.clearInterval(id)
  }, [reduced])

  // Static codes and a full ring under reduced motion.
  const step = reduced ? 0 : Math.floor(tick / WINDOW_SECONDS)
  const remaining = reduced
    ? WINDOW_SECONDS
    : WINDOW_SECONDS - (tick % WINDOW_SECONDS)
  const codes = EXAMPLE_CODES[step % EXAMPLE_CODES.length]

  return (
    <div>
      <ul
        aria-label={t('preview.label')}
        className="divide-y divide-border rounded-lg border bg-muted/40"
      >
        {EXAMPLE_LABEL_KEYS.map((key, i) => (
          <li
            key={key}
            className="flex items-center justify-between gap-3 px-3 py-2"
          >
            <span className="text-xs text-muted-foreground">
              {t(`preview.account.${key}`)}
            </span>
            <span className="flex items-center gap-2">
              <span className="font-mono text-base tracking-wider tabular-nums">
                {codes?.[i]}
              </span>
              <CountdownRing remaining={remaining} />
            </span>
          </li>
        ))}
      </ul>
      <p className="mt-1 text-center text-xs text-muted-foreground">
        {t('preview.note')}
      </p>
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
    <Dialog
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
    >
      <DialogContent size="confirm" data-two-factor-nudge="">
        <DialogHeader className="items-center text-center">
          <span
            aria-hidden="true"
            className="flex size-12 items-center justify-center rounded-full bg-primary/10 text-primary"
          >
            <ShieldCheckGlassIcon size="1.6em" />
          </span>
          <DialogTitle>{t('title')}</DialogTitle>
          <DialogDescription>{t('why')}</DialogDescription>
        </DialogHeader>
        <ExampleCodes />
        <p className="text-center text-xs text-muted-foreground">
          {t('works')}
        </p>
        <p className="text-center text-xs text-muted-foreground">
          {t('future')}
        </p>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onRemind}>
            {t('remind')}
          </Button>
          <Button type="button" onClick={onSetup}>
            {t('setup')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

// Nudges a signed-in account with no authenticator app and no passkey toward 2FA setup.
// The status query reports `available` so instances that cannot enroll TOTP never see it.
export default function TwoFactorNudge() {
  const username = useAuthUsername()
  const navigate = useNavigate()
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const [snoozed, setSnoozed] = useState(
    () => (username ? readRemindUntil(username) : 0) > Date.now(),
  )
  const quiet = QUIET_PATHS.some((p) => pathname.startsWith(p))
  const onboarding = useMeOnboarding()
  const onboardingShown = useOnboardingCardShown()
  const eligible = Boolean(username) && !snoozed && !quiet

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
  }, [eligible, pathname])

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
