import { useEffect, useRef, useState } from 'react'
import { useNavigate, useRouterState } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { DialogTitle } from '@/components/ui/dialog'
import { ModalShell } from '@/components/ui/modal-shell'
import { ShellNotice } from '@/components/shell/banners/ShellNotice'
import { TwoFactorStory } from '@/brand-assets/two-factor/TwoFactorStory'
import { useAuthUsername } from '../../hooks/useAuthUsername'
import { hasLeftOnboarding } from '../../lib/onboardingTakeover'
import {
  useMeOnboarding,
  useOnboardingCardShown,
  type MeOnboarding,
} from '../../queries/meOnboarding'
import { passkeysQueryOptions } from '../../queries/passkeys'
import { sessionQueryOptions } from '../../queries/security'
import { twoFactorStatusQueryOptions } from '../../queries/twoFactor'
import {
  REMIND_MS,
  readRemindUntil,
  writeRemindUntil,
} from './twoFactorNudgeStore'

// Prompt only on a bare landing page, so it never covers what a deep link or guide step opened.
// Advisory only: enforced two-factor policy is applied by the server.
const LANDING_URLS = ['/', '/apps']

// Matches the "running low" mark on the account page.
const LOW_RECOVERY_CODES = 3

function otherDialogOpen(): boolean {
  return (
    document.querySelector(
      '[role="dialog"]:not([data-two-factor-nudge]), [role="alertdialog"]',
    ) !== null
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
  const bodyRef = useRef<HTMLDivElement>(null)
  return (
    <ModalShell
      open={open}
      // A stray click or focus change must not snooze the prompt for a day.
      keepOpenOnOutsidePress
      // Escape and the close button count as "remind me later".
      onOpenChange={(next) => {
        if (!next) onRemind()
      }}
      size="sm"
      // Focusing the button would scroll the art out of view on a short window.
      initialFocus={bodyRef}
      // One seamless sheet of glass: no header band, footer bar or control plate.
      className="[&_[data-slot=modal-controls]]:bg-transparent [&_[data-slot=modal-controls]_button]:bg-transparent [&_[data-slot=modal-controls]_button]:text-foreground [&_[data-slot=modal-header]]:hidden"
    >
      <div
        ref={bodyRef}
        tabIndex={-1}
        className="flex flex-col items-center px-4 pt-4 pb-3 text-center outline-none"
        data-two-factor-nudge=""
      >
        <TwoFactorStory>
          <DialogTitle className="text-2xl font-bold tracking-tight text-balance">
            {t('title')}
          </DialogTitle>
        </TwoFactorStory>
        <Button
          type="button"
          size="lg"
          className="mt-7 h-12 [@media(max-height:38rem)]:mt-3 w-full rounded-full text-base font-semibold shadow-lg shadow-brand/30 transition-shadow hover:shadow-xl hover:shadow-brand/45 focus-visible:ring-2 focus-visible:ring-brand/40"
          onClick={onSetup}
        >
          {t('setup')}
        </Button>
        <Button
          type="button"
          variant="ghost"
          className="mt-2 h-10 rounded-full px-5 text-muted-foreground"
          onClick={onRemind}
        >
          {t('remind')}
        </Button>
        <p className="mt-3 text-xs text-muted-foreground">{t('future')}</p>
      </div>
    </ModalShell>
  )
}

/** The same reminder as a shell notice, so it never covers the page someone just arrived on. */
function TwoFactorNudgeNotice({
  onRemind,
  onSetup,
}: {
  onRemind: () => void
  onSetup: () => void
}) {
  const { t } = useTranslation('twoFactorNudge')
  return (
    <ShellNotice
      kind="twoFactor"
      tone="accent"
      icon={<ShieldCheckGlassIcon />}
      text={t('title')}
      dismissLabel={t('remind')}
      onDismiss={onRemind}
      action={
        <Button type="button" size="sm" className="shrink-0" onClick={onSetup}>
          {t('setup')}
        </Button>
      }
      details={<p>{t('slides.password')}</p>}
    />
  )
}

// Setup that ended within the last day, so a reload does not bring the dialog up either.
function justEnded(data: MeOnboarding | null | undefined, now: number) {
  return [data?.completed_at, data?.dismissed_at].some(
    (at) => at && now - Date.parse(at) < REMIND_MS,
  )
}

// Nudges a signed-in account with no authenticator app and no passkey toward 2FA setup.
// The status query reports `available` so instances that cannot enroll TOTP never see it.
export default function TwoFactorNudge() {
  const { t } = useTranslation('twoFactorNudge')
  const username = useAuthUsername()
  const navigate = useNavigate()
  // One string so a query or hash (which opens dialogs and sections) also defers the prompt.
  const url = useRouterState({
    select: ({ location }) =>
      `${location.pathname}${location.searchStr}${location.hash ? `#${location.hash}` : ''}`,
  })
  // Dev server only: ?preview=2fa opens the prompt for design work, without snoozing it.
  const [preview, setPreview] = useState(
    () =>
      import.meta.env.DEV &&
      new URLSearchParams(window.location.search).get('preview') === '2fa',
  )
  const [snoozed, setSnoozed] = useState(
    () => (username ? readRemindUntil(username) : 0) > Date.now(),
  )
  const [openedAt] = useState(() => Date.now())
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

  // Right after setup the dashboard comes first: the reminder stays, but as a notice.
  const quiet = hasLeftOnboarding() || justEnded(onboarding.data, openedAt)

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
  if (!latched && needsNudge && !quiet && !otherOpen) setLatched(true)

  if (!username) return null

  // The account page opens the setup dialog itself when it sees this hash.
  function openSetup() {
    void navigate({ to: '/settings/account', hash: 'two-factor' })
  }

  if (preview) {
    return (
      <TwoFactorNudgeDialog
        open
        onRemind={() => setPreview(false)}
        onSetup={() => {
          setPreview(false)
          openSetup()
        }}
      />
    )
  }

  function remind() {
    if (!username) return
    writeRemindUntil(username)
    setSnoozed(true)
    setLatched(false)
  }

  function setup() {
    remind()
    openSetup()
  }

  // Signing in with a recovery code spends one, so say so before the last one goes.
  const left = status.data?.recovery_codes_remaining
  if (
    eligible &&
    status.data?.enabled &&
    left !== undefined &&
    left <= LOW_RECOVERY_CODES
  ) {
    return (
      <ShellNotice
        kind="twoFactor"
        tone="warning"
        icon={<ShieldCheckGlassIcon />}
        text={t('codesLow', { count: left })}
        dismissLabel={t('remind')}
        onDismiss={remind}
        action={
          <Button type="button" size="sm" className="shrink-0" onClick={setup}>
            {t('newCodes')}
          </Button>
        }
      />
    )
  }

  if (quiet) {
    return needsNudge ? (
      <TwoFactorNudgeNotice onRemind={remind} onSetup={setup} />
    ) : null
  }

  return (
    <TwoFactorNudgeDialog
      open={latched && !snoozed && !gained}
      onRemind={remind}
      onSetup={setup}
    />
  )
}
