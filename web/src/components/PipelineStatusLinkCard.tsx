import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { LinkGlassIcon, TrashGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { TerminalCopyButton } from '@/components/ui/terminal-block'
import { toast } from '@/components/ui/toast'
import { requestJson } from '../queries/pipelines'
import { formatDateTime } from '@/lib/formatDate'
import { serverUrl, useServerBase } from '../lib/serverAddress'

interface StatusLink {
  path: string
  url: string
  expires_at: string
}

function useStatusLink(app: string, runId: string) {
  const url = `/api/v1/apps/${encodeURIComponent(app)}/pipeline-runs/${encodeURIComponent(runId)}/status-link`
  const onError = (e: Error) => toast.add({ title: e.message, type: 'error' })
  const create = useMutation({
    mutationFn: () =>
      requestJson<StatusLink>(url, 'create status link', { method: 'POST' }),
    onError,
  })
  const revoke = useMutation({
    mutationFn: () =>
      requestJson<{ revoked: number }>(url, 'revoke status links', {
        method: 'DELETE',
      }),
    onError,
  })
  return { create, revoke }
}

// The link is only returned once, so it lives in mutation state and nowhere else.
export function PipelineStatusLinkCard({
  app,
  runId,
}: {
  app: string
  runId: string
}) {
  const { t } = useTranslation('pipelines')
  const { create, revoke } = useStatusLink(app, runId)
  const { base } = useServerBase()
  const [confirmRevoke, setConfirmRevoke] = useState(false)
  const link = create.data
  // Without a configured public URL the server returns a relative link.
  const href = link ? serverUrl(base, link.url || link.path) : ''
  return (
    <section
      aria-labelledby="status-link"
      className="space-y-2 rounded-lg border border-border bg-card p-3"
    >
      <div className="flex flex-wrap items-center gap-2">
        <div className="min-w-48 flex-1">
          <h3
            id="status-link"
            className="text-sm font-semibold text-foreground"
          >
            {t('statusLink.title')}
          </h3>
          <p className="text-xs text-muted-foreground">
            {t('statusLink.body')}
          </p>
        </div>
        <Link
          to="/settings/security-runtime"
          search={{ q: 'pipelines.' }}
          className="text-xs text-muted-foreground underline underline-offset-2"
        >
          {t('statusLink.settings')}
        </Link>
        <Button
          size="sm"
          variant="outline"
          disabled={create.isPending}
          onClick={() => {
            revoke.reset()
            create.mutate()
          }}
        >
          <LinkGlassIcon size="1.4em" aria-hidden="true" />
          {create.isPending ? t('statusLink.creating') : t('statusLink.create')}
        </Button>
        <Button
          size="sm"
          variant="destructive"
          disabled={revoke.isPending}
          onClick={() => setConfirmRevoke(true)}
        >
          <TrashGlassIcon size="1.4em" aria-hidden="true" />
          {t('statusLink.revoke')}
        </Button>
      </div>
      <ConfirmDialog
        open={confirmRevoke}
        onOpenChange={setConfirmRevoke}
        title={t('statusLink.revokeTitle')}
        description={t('statusLink.revokeBody')}
        confirmLabel={t('statusLink.revoke')}
        tone="destructive"
        pending={revoke.isPending}
        error={revoke.error?.message ?? null}
        onConfirm={() => {
          revoke.mutate(undefined, {
            onSuccess: () => {
              setConfirmRevoke(false)
              create.reset()
            },
          })
        }}
      />
      {link ? (
        <div className="flex flex-wrap items-center gap-2">
          <Input
            readOnly
            value={href}
            aria-label={t('statusLink.url')}
            onFocus={(e) => e.currentTarget.select()}
            className="min-w-48 flex-1 font-mono text-xs"
          />
          <TerminalCopyButton text={href} />
          <p className="w-full text-xs text-muted-foreground">
            {t('statusLink.expires', {
              when: formatDateTime(new Date(link.expires_at)),
            })}
          </p>
        </div>
      ) : null}
      {revoke.data ? (
        <p role="status" className="text-xs text-muted-foreground">
          {t('statusLink.revoked', { count: revoke.data.revoked })}
        </p>
      ) : null}
    </section>
  )
}

// ref: 7368e48f5748
