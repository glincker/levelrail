import { createFileRoute } from '@tanstack/react-router'
import { brandQueryOptions } from '../queries/brand'
import { AcceptInviteForm } from '../components/AcceptInviteForm'
import { InsecureConnectionBanner } from '../components/InsecureConnectionBanner'
import { LoginShell } from '../components/LoginScreen'
import { useLinkToken } from '../lib/linkToken'

interface AcceptInviteSearch {
  // Only links sent before the fragment form carry this.
  token?: string
}

// A plain function, not a zod schema: same reasoning
// routes/reset-password.tsx's own validateResetPasswordSearch documents,
// to keep zod's ~100kB out of the eagerly-loaded route tree.
function validateAcceptInviteSearch(
  search: Record<string, unknown>,
): AcceptInviteSearch {
  const { token } = search
  return typeof token === 'string' ? { token } : {}
}

// Public, unauthenticated: reached from the link in a team-invite email
// or the copy/paste link (internal/api/invites.go's inviteURL).
export const Route = createFileRoute('/accept-invite')({
  validateSearch: validateAcceptInviteSearch,
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(brandQueryOptions()),
  component: AcceptInvitePage,
})

function AcceptInvitePage() {
  const token = useLinkToken(Route.useSearch().token)
  return (
    <LoginShell>
      <InsecureConnectionBanner />
      <AcceptInviteForm token={token} />
    </LoginShell>
  )
}
