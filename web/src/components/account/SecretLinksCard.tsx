import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { CodeBlock } from '@/components/ui/code-block'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatAbsolute } from '../../lib/dateFormat'
import { scrollIfHashed } from '../../lib/paletteFields'
import {
  useCreateSecretShare,
  useRevokeSecretShare,
  useSecretShares,
  type SecretShareItem,
} from '../../queries/secretShareCreate'
import { LoadError } from '../LoadError'

function ShareRow({ share }: Readonly<{ share: SecretShareItem }>) {
  const { t } = useTranslation('secretShare')
  const revoke = useRevokeSecretShare()
  return (
    <li className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
      <div className="min-w-0 text-sm">
        <TruncatedText
          as="p"
          text={share.source === 'text' ? t('create.pasted') : share.source}
        />
        <p className="text-xs text-muted-foreground">
          {t('expires', { when: formatAbsolute(share.expires_at) })}
        </p>
      </div>
      <ConfirmAction
        trigger={(open) => (
          <Button type="button" size="sm" variant="outline" onClick={open}>
            {t('create.delete')}
          </Button>
        )}
        title={t('create.deleteTitle')}
        consequences={[t('create.deleteConsequence')]}
        confirmLabel={t('create.delete')}
        pending={revoke.isPending}
        error={revoke.error?.message ?? null}
        onConfirm={(close) => {
          revoke.mutate(share.id, { onSuccess: close })
        }}
      />
    </li>
  )
}

export function SecretLinksCard() {
  const { t } = useTranslation('secretShare')
  const list = useSecretShares()
  const create = useCreateSecretShare()
  const [value, setValue] = useState('')
  const [hours, setHours] = useState('')
  // Held only in component state: leaving the page drops it for good.
  const [link, setLink] = useState<string | null>(null)

  const max = list.data?.max_ttl_hours ?? 0
  const ttl = Number(hours === '' ? list.data?.default_ttl_hours : hours)
  const ttlValid = Number.isInteger(ttl) && ttl >= 1 && ttl <= max
  const items = list.data?.items ?? []

  const submit = () => {
    if (!value || !ttlValid) return
    setLink(null)
    create.mutate(
      { value, ttlHours: ttl },
      {
        onSuccess: (out) => {
          setLink(`${window.location.origin}${out.path}`)
          setValue('')
          create.reset()
        },
      },
    )
  }

  return (
    <Card id="secret-links" ref={scrollIfHashed}>
      <CardHeader>
        <CardTitle>{t('create.title')}</CardTitle>
        <CardDescription>{t('create.description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        {list.isPending ? <Skeleton className="h-24 w-full" /> : null}
        {list.isError ? (
          <LoadError error={list.error} onRetry={() => void list.refetch()} />
        ) : null}
        {list.data ? (
          <>
            <form
              className="space-y-2"
              onSubmit={(e) => {
                e.preventDefault()
                submit()
              }}
            >
              <Label htmlFor="secret-link-value">{t('create.value')}</Label>
              <Textarea
                id="secret-link-value"
                value={value}
                autoComplete="off"
                spellCheck={false}
                className="font-mono [-webkit-text-security:disc]"
                onChange={(e) => {
                  setValue(e.target.value)
                }}
              />
              <div className="flex flex-wrap items-end gap-2">
                <div className="space-y-1">
                  <Label htmlFor="secret-link-hours">
                    {t('create.hours', { max })}
                  </Label>
                  <Input
                    id="secret-link-hours"
                    type="number"
                    min={1}
                    max={max}
                    value={hours === '' ? list.data.default_ttl_hours : hours}
                    onChange={(e) => {
                      setHours(e.target.value)
                    }}
                    className="w-28"
                  />
                </div>
                <Button
                  type="submit"
                  size="sm"
                  disabled={!value || !ttlValid || create.isPending}
                >
                  {create.isPending ? t('create.creating') : t('create.submit')}
                </Button>
              </div>
              {create.error ? (
                <p role="alert" className="text-sm text-destructive">
                  {create.error.message}
                </p>
              ) : null}
            </form>
            {link ? (
              <div className="space-y-2" role="status">
                <p className="text-sm font-medium">{t('create.once')}</p>
                <CodeBlock code={link} label={t('create.linkLabel')} />
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  onClick={() => {
                    setLink(null)
                  }}
                >
                  {t('create.done')}
                </Button>
              </div>
            ) : null}
            {items.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                {t('create.empty')}
              </p>
            ) : (
              <ul className="divide-y divide-border rounded-lg border border-border">
                {items.map((s) => (
                  <ShareRow key={s.id} share={s} />
                ))}
              </ul>
            )}
          </>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: 1a7d434a89a4
