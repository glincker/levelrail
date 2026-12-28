import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import {
  useMintSiteHook,
  useRevokeSiteHook,
  useSiteHook,
} from '../../queries/pagesHook'
import { formatDate } from '@/lib/formatDate'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'

/** Secret redeploy URL of a git-connected site. The URL is held in state only, never refetched. */
export default function SiteHookCard({ name }: Readonly<{ name: string }>) {
  const { t } = useTranslation('pagesSites')
  const q = useSiteHook(name)
  const mint = useMintSiteHook(name)
  const revoke = useRevokeSiteHook(name)
  const [shown, setShown] = useState('')
  const [copied, setCopied] = useState(false)
  const enabled = q.data?.enabled === true
  const [asking, setAsking] = useState<'rotate' | 'revoke' | null>(null)
  const error = mint.error ?? revoke.error

  function doMint() {
    mint.mutate(enabled, {
      onSuccess: (h) => {
        setShown(h.url ?? '')
        setCopied(false)
      },
    })
  }

  function onMint() {
    if (enabled) setAsking('rotate')
    else doMint()
  }

  function onConfirm() {
    if (asking === 'rotate') doMint()
    else {
      setShown('')
      revoke.mutate()
    }
    setAsking(null)
  }

  function onCopy() {
    void copyText(shown, () => setCopied(true))
  }

  return (
    <section
      aria-labelledby="pages-hook-title"
      className="space-y-2 rounded-lg border border-border bg-card p-3"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2
          id="pages-hook-title"
          className="text-sm font-semibold"
          title={t('hook.tip')}
        >
          {t('hook.title')}
        </h2>
        {q.isSuccess ? (
          <div className="flex items-center gap-2">
            <Button
              size="sm"
              variant="outline"
              disabled={mint.isPending}
              title={enabled ? t('hook.rotateTip') : t('hook.createTip')}
              onClick={onMint}
            >
              {enabled ? t('hook.rotate') : t('hook.create')}
            </Button>
            {enabled ? (
              <Button
                size="sm"
                variant="outline"
                disabled={revoke.isPending}
                title={t('hook.revokeTip')}
                onClick={() => {
                  setAsking('revoke')
                }}
              >
                {t('hook.revoke')}
              </Button>
            ) : null}
          </div>
        ) : null}
      </div>
      {q.isPending ? <Skeleton className="h-6 w-full" /> : null}
      {q.isError ? (
        <Alert variant="destructive" role="alert">
          <AlertDescription>{t('hook.failed')}</AlertDescription>
        </Alert>
      ) : null}
      {error ? (
        <Alert variant="destructive" role="alert">
          <AlertDescription>{error.message}</AlertDescription>
        </Alert>
      ) : null}
      {shown ? (
        <div className="flex items-center gap-2">
          <TruncatedText
            as="code"
            text={shown}
            className="min-w-0 flex-1 truncate rounded bg-muted px-2 py-1 text-xs"
          />
          <Button
            size="sm"
            variant="outline"
            title={t('hook.copyTip')}
            onClick={onCopy}
          >
            {copied ? t('hook.copied') : t('hook.copy')}
          </Button>
        </div>
      ) : null}
      {enabled && !shown && q.data?.created_at ? (
        <p className="text-xs text-muted-foreground">
          {t('hook.since', {
            date: formatDate(new Date(q.data.created_at)),
          })}
        </p>
      ) : null}
      {shown ? (
        <p className="text-xs text-muted-foreground">{t('hook.shownOnce')}</p>
      ) : null}
      <ConfirmDialog
        open={asking !== null}
        onOpenChange={(open) => {
          if (!open) setAsking(null)
        }}
        title={t('hook.title')}
        description={t(
          asking === 'rotate' ? 'hook.confirmRotate' : 'hook.confirmRevoke',
        )}
        confirmLabel={t(asking === 'rotate' ? 'hook.rotate' : 'hook.revoke')}
        tone="destructive"
        onConfirm={onConfirm}
      />
    </section>
  )
}
