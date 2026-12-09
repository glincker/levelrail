import { createFileRoute, Link } from '@tanstack/react-router'
import { ArrowLeftGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { brandQueryOptions } from '../queries/brand'
import { useBrand } from '../hooks/useBrand'
import { BrandMarkGlyph } from '../components/BrandMarkGlyph'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '../components/ui/card'
import { Alert, AlertDescription } from '../components/ui/alert'
import { ResetPasswordForm } from '../components/ResetPasswordForm'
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
  component: ResetPasswordPage,
})

function ResetPasswordPage() {
  const token = useLinkToken(Route.useSearch().token)
  const brand = useBrand()
  const brandLabel = brand.ShortName || brand.Name

  return (
    <div className="flex min-h-[70vh] flex-col items-center justify-center gap-6 px-4">
      <div className="flex flex-col items-center gap-2 text-center">
        <div
          aria-hidden="true"
          className="flex size-10 items-center justify-center rounded-lg text-base font-semibold"
        >
          <BrandMarkGlyph />
        </div>
        <span className="text-sm font-medium text-foreground">
          {brandLabel}
        </span>
      </div>
      <Card className="w-full max-w-sm shadow-sm">
        <CardHeader>
          <CardTitle>Set a new password</CardTitle>
          <CardDescription>
            Choose a new password for your account.
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          {token ? (
            <ResetPasswordForm token={token} />
          ) : (
            <Alert variant="destructive">
              <TriangleAlertGlassIcon
                className="text-tone-warning"
                size="1.7em"
              />
              <AlertDescription>
                This link is missing its reset token. Request a new one from the
                sign-in page.
              </AlertDescription>
            </Alert>
          )}
          <Link
            to="/login"
            className="flex items-center gap-1 text-sm text-muted-foreground hover:text-foreground"
          >
            <ArrowLeftGlassIcon className="size-5" />
            Back to sign in
          </Link>
        </CardContent>
      </Card>
    </div>
  )
}
