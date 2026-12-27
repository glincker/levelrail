import { createFileRoute, Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArrowLeftGlassIcon } from '@thesvg/ui-react'
import { brandQueryOptions } from '../queries/brand'
import { LoginShell } from '../components/LoginShell'
import { RootFallback } from '../components/ui/shell-skeleton'
import { Display, Lede } from '../components/ui/typography'
import {
  DeadResetLink,
  ResetPasswordForm,
} from '../components/ResetPasswordForm'
import { useLinkToken } from '../lib/linkToken'

interface ResetPasswordSearch {
  // Only links sent before the fragment form carry this.
  token?: string
}

// A plain function, not a zod schema: `validateSearch` runs as part of
// route matching, so autoCodeSplitting can't move it (or anything it
// imports) out of the eagerly-loaded route tree. Pulling in all of zod
// here for one optional string field put ~100kB of zod's core into the
// initial bundle; every other schema in this codebase lives behind a
// `component`, which autoCodeSplitting does split away.
function validateResetPasswordSearch(
  search: Record<string, unknown>,
): ResetPasswordSearch {
  const { token } = search
  return typeof token === 'string' ? { token } : {}
}

// Public, unauthenticated: reached from the link in a password-reset
// email (internal/api/password_reset.go's passwordResetURL).
export const Route = createFileRoute('/reset-password')({
  validateSearch: validateResetPasswordSearch,
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(brandQueryOptions()),
  pendingComponent: RootFallback,
  component: ResetPasswordPage,
})

function ResetPasswordPage() {
  const token = useLinkToken(Route.useSearch().token)
  const { t } = useTranslation('signIn')

  return (
    <LoginShell>
      <div className="space-y-1">
        <Display as="h1" size="greeting">
          {t('reset.title')}
        </Display>
        <Lede>{t('reset.description')}</Lede>
      </div>
      {token ? (
        <ResetPasswordForm token={token} />
      ) : (
        <DeadResetLink reason="missing" />
      )}
      <Link
        to="/login"
        className="inline-flex min-h-11 w-fit items-center gap-2 text-sm text-muted-foreground hover:text-foreground"
      >
        <ArrowLeftGlassIcon
          className="size-4 rtl:rotate-180"
          aria-hidden="true"
        />
        {t('reset.back')}
      </Link>
    </LoginShell>
  )
}
