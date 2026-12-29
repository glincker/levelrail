import { useEffect } from 'react'
import { createFileRoute, useNavigate, useRouter } from '@tanstack/react-router'
import { LoginShell } from '../components/LoginShell'
import { SetPasswordWizard } from '../components/signin/SetPasswordWizard'
import { RootFallback } from '../components/ui/shell-skeleton'
import { LevelrailLoader } from '../components/ui/levelrail-loader'
import { safeReturnPath } from '../lib/connectionState'
import { isPasswordWizardOpen } from '../lib/passwordDue'
import { goAfterLogin } from '../queries/auth'
import { brandQueryOptions } from '../queries/brand'

interface SetPasswordSearch {
  redirect?: string
}

// Reached only while a session holds a temporary password, see routes/__root.tsx.
export const Route = createFileRoute('/set-password')({
  validateSearch: (search: Record<string, unknown>): SetPasswordSearch => {
    const back = safeReturnPath(search.redirect)
    return back ? { redirect: back } : {}
  },
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(brandQueryOptions()),
  pendingComponent: RootFallback,
  component: SetPasswordPage,
})

function SetPasswordPage() {
  const open = isPasswordWizardOpen()
  const navigate = useNavigate()
  const router = useRouter()
  // Nothing to set: a bookmark, or a reload during the optional steps.
  useEffect(() => {
    if (!isPasswordWizardOpen()) goAfterLogin(navigate, router)
  }, [navigate, router])
  if (!open) {
    return (
      <div aria-busy="true" className="grid h-dvh place-items-center">
        <LevelrailLoader size="page" decorative />
      </div>
    )
  }
  return (
    <LoginShell>
      <SetPasswordWizard />
    </LoginShell>
  )
}

// ref: 6533a0337fb7
