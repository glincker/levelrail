import { createFileRoute, redirect } from '@tanstack/react-router'
import { fetchSession } from '../../queries/security'
import { clearStoredUsername, setStoredUsername } from '../../lib/authStore'
import { isServerReturnPath, safeReturnPath } from '../../lib/connectionState'

interface CompleteSearch {
  to?: string
}

// The OAuth callback redirects the browser here after setting the
// session cookie. This route bridges that into the client-side
// authStore heuristic before landing where the sign-in started.
export const Route = createFileRoute('/oauth/complete')({
  validateSearch: (search: Record<string, unknown>): CompleteSearch => {
    // Checked again here: the address bar is editable.
    const to = safeReturnPath(search.to)
    return to ? { to } : {}
  },
  beforeLoad: async ({ search }) => {
    const back = safeReturnPath(search.to)
    try {
      const session = await fetchSession()
      setStoredUsername(session.username)
    } catch {
      // A stale name would bounce the login page away before it can speak.
      clearStoredUsername()
      const query = new URLSearchParams({ oauth_error: 'generic' })
      if (back) query.set('redirect', back)
      redirect({ href: `/login?${query.toString()}`, throw: true })
      return
    }
    if (back && isServerReturnPath(back)) {
      window.location.replace(back)
      return
    }
    redirect({ href: back ?? '/', throw: true })
  },
  component: () => null,
})
