import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { createFileRoute, redirect } from '@tanstack/react-router'
import { isServerReturnPath, safeReturnPath } from '../lib/connectionState'
import { getStoredUsername } from '../lib/authStore'
import { brandQueryOptions } from '../queries/brand'
import { RootFallback } from '../components/ui/shell-skeleton'
import { LoginScreen } from '../components/LoginScreen'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import { useAuthUsername } from '../hooks/useAuthUsername'
import {
  forgetSetupToken,
  rememberSetupToken,
  rememberedSetupToken,
  setupTokenFromHash,
} from '../lib/setupTokenHash'
import { setupStatusQueryOptions } from '../queries/auth'
import { sessionLinkFromHash } from '../lib/sessionLinkHash'
import { loginLinkFromHash } from '../lib/loginLinkHash'
import {
  clearSessionEndReason,
  sessionEndReason,
} from '../lib/sessionEndReason'

interface LoginSearch {
  redirect?: string
  session_link?: string
  approval?: string
  signed_out?: 'session'
  password?: '1'
}

// Plain function rather than zod so validateSearch stays out of the eagerly loaded bundle.
function validateLoginSearch(search: Record<string, unknown>): LoginSearch {
  const { session_link: sessionLink, approval } = search
  const redirectTo = safeReturnPath(search.redirect)
  return {
    ...(redirectTo ? { redirect: redirectTo } : {}),
    ...(typeof sessionLink === 'string' && sessionLink !== ''
      ? { session_link: sessionLink }
      : {}),
    ...(typeof approval === 'string' && /^la_[\w-]{1,64}$/.test(approval)
      ? { approval }
      : {}),
    ...(search.password === '1' ||
    search.password === 1 ||
    search.password === true ||
    search.password === 'true'
      ? { password: '1' as const }
      : {}),
    ...(search.signed_out === 'session'
      ? { signed_out: 'session' as const }
      : {}),
  }
}

export const Route = createFileRoute('/login')({
  validateSearch: validateLoginSearch,
  beforeLoad: ({ search, location }) => {
    // A one-time link wins over whatever name this browser remembers.
    if (
      sessionLinkFromHash(location.hash) ||
      loginLinkFromHash(location.hash)
    ) {
      return
    }
    // A stale stored name must not skip the form on the way back to an app.
    if (search.redirect && isServerReturnPath(search.redirect)) {
      return
    }
    if (getStoredUsername() !== null) {
      if (search.redirect) redirect({ href: search.redirect, throw: true })
      redirect({ to: '/', throw: true })
    }
  },
  // Branding is needed before a session exists and this route may be the first to load.
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(brandQueryOptions()),
  pendingComponent: RootFallback,
  component: LoginPage,
})

function LoginPage() {
  // visit counts reopened links, so the same token still brings setup back.
  const [setup, setSetup] = useState(() => ({
    token: setupTokenFromHash(window.location.hash),
    visit: 0,
  }))
  const [remembered] = useState(rememberedSetupToken)
  const needsSetup = useQuery(setupStatusQueryOptions()).data?.needs_setup
  useEffect(() => {
    if (needsSetup === false) forgetSetupToken()
    else if (setup.token) rememberSetupToken(setup.token)
  }, [setup, needsSetup])
  useEffect(() => {
    const take = () => {
      const token = setupTokenFromHash(window.location.hash)
      if (token) {
        setSetup((prev) => ({ token, visit: prev.visit + 1 }))
      }
    }
    window.addEventListener('hashchange', take)
    return () => {
      window.removeEventListener('hashchange', take)
    }
  }, [])
  useEffect(() => {
    if (setup.token) {
      window.history.replaceState(
        null,
        '',
        window.location.pathname + window.location.search,
      )
    }
  }, [setup])
  const [hashLink, setHashLink] = useState(() =>
    sessionLinkFromHash(window.location.hash),
  )
  useEffect(() => {
    // The desktop app loads a link into an already open sign-in page, which only changes the fragment.
    const take = () => {
      const next = sessionLinkFromHash(window.location.hash)
      if (next) {
        setHashLink(next)
      }
    }
    window.addEventListener('hashchange', take)
    return () => {
      window.removeEventListener('hashchange', take)
    }
  }, [])
  useEffect(() => {
    if (hashLink) {
      window.history.replaceState(
        null,
        '',
        window.location.pathname + window.location.search,
      )
    }
  }, [hashLink])
  const [loginLink, setLoginLink] = useState(() =>
    loginLinkFromHash(window.location.hash),
  )
  useEffect(() => {
    const take = () => {
      const next = loginLinkFromHash(window.location.hash)
      if (next) {
        setLoginLink(next)
      }
    }
    window.addEventListener('hashchange', take)
    return () => {
      window.removeEventListener('hashchange', take)
    }
  }, [])
  useEffect(() => {
    // The token leaves the address bar and history as soon as it is read.
    if (loginLink) {
      window.history.replaceState(
        null,
        '',
        window.location.pathname + window.location.search,
      )
    }
  }, [loginLink])
  const {
    session_link: sessionLink,
    approval,
    signed_out: signedOut,
    password,
  } = Route.useSearch()
  const { t } = useTranslation('signIn')
  const [endReason] = useState(sessionEndReason)
  // Said once: a later sign-out must not repeat an old reason.
  useEffect(() => clearSessionEndReason, [])
  const username = useAuthUsername()
  // A signed-in visitor opening a one-time link keeps the page; a fresh sign-in drops it.
  const [signedInOnArrival] = useState(() => username !== null)
  if (username !== null && !signedInOnArrival) {
    return (
      <div aria-busy="true" className="grid h-dvh place-items-center">
        <LevelrailLoader size="page" decorative />
        <p role="status" className="sr-only">
          {t('login.signingIn')}
        </p>
      </div>
    )
  }
  return (
    <LoginScreen
      // A remembered token counts only while the server still waits for its first admin.
      setup={setup.token ?? (needsSetup ? remembered : undefined)}
      setupVisit={setup.visit}
      sessionLink={hashLink ?? sessionLink}
      onDismissSessionLink={() => {
        setHashLink(undefined)
      }}
      loginLink={loginLink}
      onDismissLoginLink={() => {
        setLoginLink(undefined)
      }}
      resumeApprovalId={approval}
      sessionEnded={signedOut === 'session'}
      endReason={endReason}
      passwordMode={password === '1'}
    />
  )
}
