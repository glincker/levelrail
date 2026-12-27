import { createFileRoute, Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArrowLeftGlassIcon } from '@thesvg/ui-react'
import { brandQueryOptions } from '../queries/brand'
import { LoginShell } from '../components/LoginShell'
import { RootFallback } from '../components/ui/shell-skeleton'
import { Display } from '../components/ui/typography'
import { ForgotPasswordForm } from '../components/ForgotPasswordForm'

// Public, unauthenticated, reached from LoginForm.tsx's "Forgot
// password?" link.
export const Route = createFileRoute('/forgot-password')({
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(brandQueryOptions()),
  pendingComponent: RootFallback,
  component: ForgotPasswordPage,
})

function ForgotPasswordPage() {
  const { t } = useTranslation('signIn')
  return (
    <LoginShell>
      <div data-step="5" className="flex flex-col gap-6">
        <Display as="h1" size="greeting">
          {t('forgot.title')}
        </Display>
        <ForgotPasswordForm />
        <Link
          to="/login"
          className="inline-flex min-h-11 w-fit items-center gap-2 text-sm text-muted-foreground hover:text-foreground"
        >
          <ArrowLeftGlassIcon
            className="size-4 rtl:rotate-180"
            aria-hidden="true"
          />
          {t('forgot.back')}
        </Link>
      </div>
    </LoginShell>
  )
}
