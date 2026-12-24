import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  EyeGlassIcon,
  GitBranchGlassIcon,
  RefreshCwGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { RelativeTime } from '@/components/kit/RelativeTime'
import type { Tone } from '@/components/kit/tone'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { DataListRow } from '@/components/ui/data-list-row'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { SectionCard } from '@/components/ui/section-card'
import { StatusBadge } from '@/components/ui/status-badge'
import { toast } from '@/components/ui/toast'
import { TruncatedText } from '@/components/ui/TruncatedText'
import {
  useDeleteTemplateSource,
  useSyncTemplateSource,
  useTemplateSourceEntries,
  type TemplateSource,
  type TemplateSourceEntry,
  type TemplateSourceSyncOutcome,
} from '../../../queries/templateSources'
import { ReviewTemplateDialog } from './ReviewTemplateDialog'

const PAGE_SIZE = 50
const STATUS_TONE: Record<string, Tone> = {
  ok: 'success',
  partial: 'warning',
  error: 'danger',
}

export function TemplateSourceCard({
  source,
  enabled,
}: {
  source: TemplateSource
  enabled: boolean
}) {
  const { t } = useTranslation('templateSources')
  const sync = useSyncTemplateSource()
  const remove = useDeleteTemplateSource()
  const [removing, setRemoving] = useState(false)
  const known = ['ok', 'partial', 'error', 'pending'].includes(source.status)

  return (
    <SectionCard
      icon={<GitBranchGlassIcon className="size-5" />}
      title={
        <span className="flex flex-wrap items-center gap-2">
          {source.name}
          <StatusBadge
            tone={STATUS_TONE[source.status] ?? 'neutral'}
            label={known ? t(`status.${source.status}`) : source.status}
          />
        </span>
      }
      description={
        <TruncatedText
          text={
            source.ref ? `${source.git_url} (${source.ref})` : source.git_url
          }
          className="block truncate font-mono text-xs"
        />
      }
      actions={
        <>
          <Button
            size="sm"
            variant="outline"
            writeAction
            disabled={!enabled}
            loading={sync.isPending}
            onClick={() => sync.mutate(source.name)}
          >
            <RefreshCwGlassIcon size="1.4em" />
            {t('sync.action')}
          </Button>
          <Button
            size="icon-sm"
            variant="ghost"
            writeAction
            aria-label={t('remove.action', { name: source.name })}
            title={t('remove.action', { name: source.name })}
            onClick={() => setRemoving(true)}
          >
            <TrashGlassIcon size="1.4em" />
          </Button>
        </>
      }
    >
      <p className="flex flex-wrap gap-x-3 gap-y-1 text-xs text-muted-foreground">
        {source.last_sync ? (
          <span>
            {t('sync.last')} <RelativeTime at={source.last_sync} />
          </span>
        ) : (
          <span>{t('sync.never')}</span>
        )}
        {source.commit_sha ? (
          <span className="font-mono" title={source.commit_sha}>
            {source.commit_sha.slice(0, 12)}
          </span>
        ) : null}
        {source.deploy_key_app ? (
          <span>{t('keyFrom', { app: source.deploy_key_app })}</span>
        ) : null}
      </p>
      {sync.isError || (source.status === 'error' && source.status_detail) ? (
        <Alert variant="destructive">
          <AlertDescription className="break-words">
            {sync.error?.message ?? source.status_detail}
          </AlertDescription>
        </Alert>
      ) : null}
      {sync.data && !sync.isPending ? (
        <SyncChanges outcome={sync.data} />
      ) : null}
      {!sync.data && source.status === 'partial' && source.status_detail ? (
        <p className="text-xs break-words text-muted-foreground">
          {t('sync.skipped')} {source.status_detail}
        </p>
      ) : null}
      {source.last_sync ? (
        <Entries source={source.name} enabled={enabled} />
      ) : null}
      <ConfirmDialog
        open={removing}
        onOpenChange={(open) => {
          setRemoving(open)
          if (!open) remove.reset()
        }}
        tone="destructive"
        title={t('remove.title', { name: source.name })}
        description={t('remove.description')}
        confirmLabel={t('remove.confirm')}
        pending={remove.isPending}
        error={remove.error?.message}
        onConfirm={() => {
          remove.mutate(source.name, {
            onSuccess: () => {
              toast.add({
                type: 'success',
                title: t('remove.done', { name: source.name }),
              })
            },
          })
        }}
      />
    </SectionCard>
  )
}

function SyncChanges({ outcome }: { outcome: TemplateSourceSyncOutcome }) {
  const { t } = useTranslation('templateSources')
  const { added, changed, removed } = outcome.changes
  const groups = [
    { label: t('sync.added'), ids: added },
    { label: t('sync.changed'), ids: changed },
    { label: t('sync.removed'), ids: removed },
    { label: t('sync.skipped'), ids: outcome.skipped },
  ].filter((g) => g.ids.length > 0)
  return (
    <div
      role="status"
      className="space-y-1 rounded-lg bg-muted/40 px-3 py-2 text-xs"
    >
      {groups.length === 0 ? <p>{t('sync.noChanges')}</p> : null}
      {groups.map((g) => (
        <p key={g.label} className="max-h-32 overflow-y-auto break-words">
          <span className="font-medium">{g.label}</span>{' '}
          <span className="text-muted-foreground">{g.ids.join(', ')}</span>
        </p>
      ))}
    </div>
  )
}

function Entries({ source, enabled }: { source: string; enabled: boolean }) {
  const { t } = useTranslation('templateSources')
  const entries = useTemplateSourceEntries(source)
  const [shown, setShown] = useState(PAGE_SIZE)
  const [open, setOpen] = useState<TemplateSourceEntry | null>(null)

  if (entries.isPending) return <ListSkeleton />
  if (entries.isError) {
    return (
      <p role="alert" className="text-sm text-destructive">
        {entries.error.message}
      </p>
    )
  }
  // What still needs a decision comes first.
  const rows = [...entries.data].sort(
    (a, b) =>
      Number(a.review === 'approved') - Number(b.review === 'approved') ||
      a.id.localeCompare(b.id),
  )
  if (rows.length === 0) {
    return <p className="text-sm text-muted-foreground">{t('entries.none')}</p>
  }
  return (
    <>
      <ul aria-label={t('entries.label', { name: source })}>
        {rows.slice(0, shown).map((e) => {
          const approved = e.review === 'approved'
          return (
            <DataListRow
              key={e.id}
              title={e.name}
              subtitle={<span className="font-mono">{e.id}</span>}
              wrapStatus
              status={
                <StatusBadge
                  tone={approved ? 'success' : 'warning'}
                  label={t(
                    approved ? 'entries.approved' : 'entries.needsReview',
                  )}
                />
              }
              actions={
                <Button
                  size="sm"
                  variant={approved ? 'ghost' : 'outline'}
                  aria-label={t('entries.reviewName', { name: e.id })}
                  onClick={() => setOpen(e)}
                >
                  <EyeGlassIcon size="1.4em" />
                  {t(approved ? 'entries.view' : 'entries.review')}
                </Button>
              }
            />
          )
        })}
      </ul>
      {rows.length > shown ? (
        <Button
          size="sm"
          variant="ghost"
          onClick={() => setShown((n) => n + PAGE_SIZE)}
        >
          {t('entries.more', { left: rows.length - shown })}
        </Button>
      ) : null}
      {open ? (
        <ReviewTemplateDialog
          source={source}
          entry={open}
          enabled={enabled}
          onClose={() => setOpen(null)}
        />
      ) : null}
    </>
  )
}

// ref: 9d0196ff8ef7
