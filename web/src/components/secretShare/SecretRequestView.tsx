import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ShieldAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { formatAbsolute } from '../../lib/dateFormat'
import {
  useAnswerSecretRequest,
  useSecretRequestInfo,
} from '../../queries/secretRequests'

export function SecretRequestView({ token }: Readonly<{ token: string }>) {
  const { t } = useTranslation('secretShare')
  const info = useSecretRequestInfo(token)
  const answer = useAnswerSecretRequest(token)
  const [values, setValues] = useState<Record<string, string>>({})
  const complete = info.data?.fields.every((f) => values[f]) ?? false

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
            {t('answer.title')}
          </CardTitle>
          {info.data ? (
            <CardDescription>
              {t('answer.description', {
                who: info.data.requested_by,
                app: info.data.app,
              })}
            </CardDescription>
          ) : null}
        </CardHeader>
        <CardContent className="space-y-3" aria-live="polite">
          {answer.isSuccess ? (
            <p className="text-sm">{t('answer.sent')}</p>
          ) : info.isError ? (
            <Alert variant="destructive">
              <AlertDescription>{t('gone')}</AlertDescription>
            </Alert>
          ) : info.isPending ? (
            <p className="text-sm text-muted-foreground">{t('loading')}</p>
          ) : (
            <form
              className="space-y-3"
              onSubmit={(e) => {
                e.preventDefault()
                if (complete) {
                  answer.mutate(values, {
                    onSuccess: () => {
                      setValues({})
                    },
                  })
                }
              }}
            >
              {info.data.note ? (
                <p className="text-sm break-words whitespace-pre-wrap">
                  {info.data.note}
                </p>
              ) : null}
              {info.data.fields.map((f) => (
                <div key={f} className="space-y-1">
                  <Label htmlFor={`request-${f}`} className="font-mono">
                    {f}
                  </Label>
                  <Textarea
                    id={`request-${f}`}
                    value={values[f] ?? ''}
                    autoComplete="off"
                    spellCheck={false}
                    className="font-mono [-webkit-text-security:disc]"
                    onChange={(e) => {
                      setValues((v) => ({ ...v, [f]: e.target.value }))
                    }}
                  />
                </div>
              ))}
              {answer.error ? (
                <p role="alert" className="text-sm text-destructive">
                  {answer.error.message}
                </p>
              ) : null}
              <Button
                type="submit"
                size="sm"
                disabled={!complete || answer.isPending}
              >
                {answer.isPending ? t('answer.sending') : t('answer.send')}
              </Button>
              <p className="text-xs text-muted-foreground">
                {t('expires', { when: formatAbsolute(info.data.expires_at) })}
              </p>
            </form>
          )}
        </CardContent>
      </Card>
    </main>
  )
}

// ref: e31c0f52b1ec
