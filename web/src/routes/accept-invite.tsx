import { createFileRoute, Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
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
import { AcceptInviteForm } from '../components/AcceptInviteForm'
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
  const { t } = useTranslation('signIn')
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
          <CardTitle>{t('invite.title')}</CardTitle>
          <CardDescription>{t('invite.description')}</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          {token ? (
            <AcceptInviteForm token={token} />
          ) : (
            <Alert variant="destructive">
              <TriangleAlertGlassIcon
                className="text-tone-warning"
                size="1.7em"
              />
              <AlertDescription>{t('invite.missingToken')}</AlertDescription>
            </Alert>
          )}
          <Link
            to="/login"
            className="flex items-center gap-1 text-sm text-muted-foreground hover:text-foreground"
          >
            <ArrowLeftGlassIcon className="size-5" />
            {t('invite.back')}
          </Link>
        </CardContent>
      </Card>
    </div>
  )
}
