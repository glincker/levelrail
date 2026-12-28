import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { InfoTip } from '@/components/kit/InfoTip'
import {
  useCreateSiteDeployToken,
  useRevokeSiteDeployToken,
  useSiteDeployTokens,
} from '../../queries/pagesCiTokens'
import { ciSnippets } from './ciSnippets'
import { formatDate } from '@/lib/formatDate'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useServerBase } from '../../lib/serverAddress'
import { DEFAULT_SOON_DAYS, tokenExpiry } from '../../lib/tokenExpiry'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'

type Snippet = keyof ReturnType<typeof ciSnippets>

function ExpiryWarning({ at, now }: Readonly<{ at?: string; now: number }>) {
  const { t } = useTranslation('pagesSites')
  const { state } = tokenExpiry(at, now, DEFAULT_SOON_DAYS)
  if (state !== 'soon' && state !== 'expired') return null
  return (
    <span className="ml-1 font-medium text-destructive">
      {state === 'soon' ? t('ci.expiresSoon') : t('ci.expired')}
    </span>
  )
}

/** Deploy-only tokens for one site plus copyable CI snippets. The secret is held in state only. */
export default function SiteCiCard({ name }: Readonly<{ name: string }>) {
  const { t } = useTranslation('pagesSites')
  const q = useSiteDeployTokens(name)
  const create = useCreateSiteDeployToken(name)
  const revoke = useRevokeSiteDeployToken(name)
  const [shown, setShown] = useState('')
  const [copied, setCopied] = useState('')
  const [now] = useState(() => Date.now())
  const { base } = useServerBase()
  const snippets = ciSnippets(name, base)
  const active = (q.data ?? []).filter((x) => !x.revoked_at)
  const [asking, setAsking] = useState<{ id: string; name: string } | null>(
    null,
  )
  const error = create.error ?? revoke.error

  function copy(id: string, text: string) {
    void copyText(text, () => setCopied(id))
  }

  return (
    <section
      aria-labelledby="pages-ci-title"
      className="space-y-2 rounded-lg border border-border bg-card p-3"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2
          id="pages-ci-title"
          className="flex items-center gap-1 text-sm font-semibold"
        >
          {t('ci.title')}
          <InfoTip>{t('ci.tip')}</InfoTip>
        </h2>
        <Button
          size="sm"
          variant="outline"
          disabled={create.isPending}
          title={t('ci.createTip')}
          onClick={() =>
            create.mutate('ci', {
              onSuccess: (r) => {
                setShown(r.token ?? '')
                setCopied('')
              },
            })
          }
        >
          {t('ci.create')}
        </Button>
      </div>
      {q.isPending ? <Skeleton className="h-6 w-full" /> : null}
      {q.isError ? (
        <Alert variant="destructive" role="alert">
          <AlertDescription>{t('ci.failed')}</AlertDescription>
        </Alert>
      ) : null}
      {error ? (
        <Alert variant="destructive" role="alert">
          <AlertDescription>{error.message}</AlertDescription>
        </Alert>
      ) : null}
      {shown ? (
        <div className="space-y-1">
          <div className="flex items-center gap-2">
            <TruncatedText
              as="code"
              text={shown}
              className="min-w-0 flex-1 truncate rounded bg-muted px-2 py-1 text-xs"
            />
            <Button
              size="sm"
              variant="outline"
              onClick={() => copy('token', shown)}
            >
              {copied === 'token' ? t('ci.copied') : t('ci.copy')}
            </Button>
          </div>
          <p className="text-xs text-muted-foreground">{t('ci.shownOnce')}</p>
        </div>
      ) : null}
      {active.length > 0 ? (
        <ul className="space-y-1">
          {active.map((tok) => (
            <li
              key={tok.id}
              className="flex items-center justify-between gap-2 text-xs"
            >
              <span className="min-w-0 truncate">
                {tok.name}
                {tok.expires_at
                  ? ` · ${t('ci.expires', { date: formatDate(new Date(tok.expires_at)) })}`
                  : ''}
                {' · '}
                {tok.last_used_at
                  ? t('ci.lastUsed', {
                      date: formatDate(new Date(tok.last_used_at)),
                    })
                  : t('ci.neverUsed')}
                <ExpiryWarning at={tok.expires_at} now={now} />
              </span>
              <Button
                size="sm"
                variant="outline"
                disabled={revoke.isPending}
                title={t('ci.revokeTip')}
                onClick={() => {
                  setAsking({ id: tok.id, name: tok.name })
                }}
              >
                {t('ci.revoke')}
              </Button>
            </li>
          ))}
        </ul>
      ) : null}
      <Tabs defaultValue="github">
        <TabsList className="grid w-full grid-cols-3">
          <TabsTrigger value="github">{t('ci.github')}</TabsTrigger>
          <TabsTrigger value="gitlab">{t('ci.gitlab')}</TabsTrigger>
          <TabsTrigger value="curl">{t('ci.curl')}</TabsTrigger>
        </TabsList>
        {(Object.keys(snippets) as Snippet[]).map((k) => (
          <TabsContent key={k} value={k} className="space-y-1 pt-2">
            <pre className="overflow-x-auto rounded bg-muted p-2 text-xs">
              {snippets[k]}
            </pre>
            <Button
              size="sm"
              variant="outline"
              onClick={() => copy(k, snippets[k])}
            >
              {copied === k ? t('ci.copied') : t('ci.copy')}
            </Button>
          </TabsContent>
        ))}
      </Tabs>
      <ConfirmDialog
        open={asking !== null}
        onOpenChange={(open) => {
          if (!open) setAsking(null)
        }}
        title={asking?.name}
        description={t('ci.confirmRevoke')}
        confirmLabel={t('ci.revoke')}
        tone="destructive"
        onConfirm={() => {
          if (asking) {
            setShown('')
            revoke.mutate(asking.id)
          }
          setAsking(null)
        }}
      />
    </section>
  )
}
