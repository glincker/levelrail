import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { CheckGlassIcon, ShieldAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { useCopyToClipboard } from '../hooks/useCopyToClipboard'
import { formatAbsolute } from '../lib/dateFormat'
import { useOpenSecretShare, useSecretShareMeta } from '../queries/secretShare'

// Public: the recipient of a one-time link. Looking never consumes; only the button does.
export const Route = createFileRoute('/s/$token')({
  component: SecretSharePage,
})

export function SecretSharePage() {
  const { token } = Route.useParams()
  return <SecretShareView token={token} />
}

export function SecretShareView({ token }: { token: string }) {
  const { t } = useTranslation('secretShare')
  const meta = useSecretShareMeta(token)
  const open = useOpenSecretShare(token)
  const { copied, copy } = useCopyToClipboard()
  // Gone covers unknown, used and expired alike: the server answers one uniform 404.
  const gone = meta.isError || (open.isError && open.error.message !== '')
  const value = open.data

  return (
    <main className="flex min-h-[70vh] items-center justify-center px-4">
      <meta name="robots" content="noindex" />
      <Card className="w-full max-w-md shadow-sm">
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <ShieldAlertGlassIcon
              className="size-6 text-tone-warning"
              aria-hidden="true"
            />
            {t('title')}
          </CardTitle>
          <CardDescription>
            {value === undefined ? t('description') : t('usedDescription')}
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-3" aria-live="polite">
          {value !== undefined ? (
            <>
              <Badge variant="warning">{t('used')}</Badge>
              <pre
                className="overflow-x-auto rounded-md border bg-muted px-3 py-2 font-mono text-sm break-all whitespace-pre-wrap"
                data-testid="shared-value"
              >
                {value}
              </pre>
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => {
                  copy(value)
                }}
              >
                {copied ? (
                  <CheckGlassIcon className="size-4" aria-hidden="true" />
                ) : null}
                {copied ? t('copied') : t('copy')}
              </Button>
              <p className="text-xs text-muted-foreground">{t('usedHint')}</p>
            </>
          ) : gone ? (
            <Alert variant="destructive">
              <AlertDescription>{t('gone')}</AlertDescription>
            </Alert>
          ) : meta.isPending ? (
            <p className="text-sm text-muted-foreground">{t('loading')}</p>
          ) : (
            <>
              <p className="text-xs text-muted-foreground">
                {t('expires', { when: formatAbsolute(meta.data.expires_at) })}
              </p>
              <Button
                type="button"
                size="sm"
                disabled={open.isPending}
                onClick={() => {
                  open.mutate()
                }}
              >
                {open.isPending ? t('revealing') : t('reveal')}
              </Button>
              <p className="text-xs text-muted-foreground">{t('revealHint')}</p>
            </>
          )}
        </CardContent>
      </Card>
    </main>
  )
}

// ref: 0a1cde7fcc2e
