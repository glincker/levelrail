import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { SkeletonLine } from '@/components/kit'
import { ChangeList } from '../stacks/StackDiffView'
import { LoadError } from '../LoadError'
import { formatDateTime } from '../../lib/formatDate'
import {
  usePreviousSnapshotId,
  useSnapshot,
  useSnapshotDiff,
  useUpdateSnapshot,
} from '../../queries/timeMachine'
import type {
  ResourceRef,
  RestoreRequest,
  SnapshotCause,
  SnapshotDiffItem,
} from '../../types/timeMachine'
import { useSentenceText } from './useSentenceText'

export type DetailTab = 'change' | 'now'

const SHOWN_CAUSES = 3

function Causes({ causes }: Readonly<{ causes: SnapshotCause[] }>) {
  const { t } = useTranslation('timeMachine')
  const [all, setAll] = useState(false)
  const hidden = causes.length - SHOWN_CAUSES
  return (
    <div className="space-y-1 text-xs text-muted-foreground">
      <ul className="space-y-0.5">
        {(all ? causes : causes.slice(0, SHOWN_CAUSES)).map((c) => (
          <li
            key={`${c.actor} ${c.method} ${c.path}`}
            className="wrap-anywhere"
          >
            {c.actor} <span className="font-mono">{c.method}</span>{' '}
            <span className="font-mono">{c.path}</span>
            {c.count > 1 ? ` x${c.count}` : null}
          </li>
        ))}
      </ul>
      {hidden > 0 ? (
        <Button
          type="button"
          size="xs"
          variant="ghost"
          aria-expanded={all}
          onClick={() => {
            setAll(!all)
          }}
        >
          {all ? t('detail.fewer') : t('detail.more', { count: hidden })}
        </Button>
      ) : null}
    </div>
  )
}

function LabelEditor({ id, label }: Readonly<{ id: number; label: string }>) {
  const { t } = useTranslation('timeMachine')
  const update = useUpdateSnapshot()
  const [draft, setDraft] = useState<string | null>(null)
  if (draft === null)
    return (
      <div className="flex flex-wrap items-center gap-2 text-sm">
        {label ? <span className="wrap-anywhere">{label}</span> : null}
        <Button
          type="button"
          size="xs"
          variant="ghost"
          onClick={() => {
            update.reset()
            setDraft(label)
          }}
        >
          {t(label ? 'label.edit' : 'label.add')}
        </Button>
      </div>
    )
  return (
    <form
      className="flex flex-wrap items-center gap-2"
      onSubmit={(e) => {
        e.preventDefault()
        update.mutate(
          { id, label: draft.trim() },
          {
            onSuccess: () => {
              setDraft(null)
            },
          },
        )
      }}
    >
      <Input
        aria-label={t('save.label')}
        className="max-w-64"
        autoFocus
        value={draft}
        onChange={(e) => {
          setDraft(e.target.value)
        }}
      />
      <Button type="submit" size="xs" disabled={update.isPending}>
        {t('label.save')}
      </Button>
      <Button
        type="button"
        size="xs"
        variant="ghost"
        onClick={() => {
          setDraft(null)
        }}
      >
        {t('restore.cancel')}
      </Button>
      {update.isError ? (
        <p role="alert" className="basis-full text-xs text-destructive">
          {update.error.message}
        </p>
      ) : null}
    </form>
  )
}

function Diff({
  from,
  to,
  emptyText,
  onRestore,
}: Readonly<{
  from: number
  to: number | 'now'
  emptyText: string
  onRestore: (resource: ResourceRef) => void
}>) {
  const { t } = useTranslation('timeMachine')
  const diff = useSnapshotDiff(from, to)
  if (diff.isError)
    return (
      <LoadError
        title={t('detail.diffFailed')}
        error={diff.error}
        onRetry={() => void diff.refetch()}
      />
    )
  if (!diff.data) return <SkeletonLine />
  const items: SnapshotDiffItem[] = diff.data.items ?? []
  if (items.length === 0)
    return <p className="text-sm text-muted-foreground">{emptyText}</p>
  return (
    <ul className="space-y-3">
      {items.map((item) => (
        <li key={`${item.kind}/${item.name}`} className="space-y-1">
          <ChangeList
            changes={[
              {
                kind: item.kind,
                name: item.name,
                action: item.op,
                fields: item.fields?.map((f) => ({
                  path: f.path,
                  op: 'change' as const,
                  old: f.old,
                  new: f.new,
                })),
              },
            ]}
          />
          {/* Added items did not exist at the earlier point, so there is nothing to put back. */}
          {item.op === 'added' ? null : (
            <Button
              type="button"
              size="xs"
              variant="outline"
              onClick={() => {
                onRestore({ kind: item.kind, name: item.name })
              }}
            >
              {t(to === 'now' ? 'detail.restoreOne' : 'detail.putBack', {
                name: item.name,
              })}
            </Button>
          )}
        </li>
      ))}
    </ul>
  )
}

export function SnapshotDetail({
  id,
  tab,
  onTab,
  onClose,
  onRestore,
}: Readonly<{
  id: number
  tab: DetailTab
  onTab: (tab: DetailTab) => void
  onClose: () => void
  onRestore: (request: RestoreRequest) => void
}>) {
  const { t } = useTranslation('timeMachine')
  const sentence = useSentenceText()
  const snapshot = useSnapshot(id)
  const previous = usePreviousSnapshotId(id)
  const heading = useRef<HTMLHeadingElement>(null)
  const loaded = snapshot.data?.id
  // Focus moves to the panel once so it scrolls into view on a narrow screen.
  useEffect(() => {
    if (loaded !== undefined) heading.current?.focus()
  }, [loaded])
  const restoreFrom = (snapshotId: number) => (resource: ResourceRef) => {
    onRestore({ snapshotId, resources: [resource] })
  }

  if (snapshot.isError)
    return (
      <LoadError
        title={t('detail.loadFailed')}
        error={snapshot.error}
        onRetry={() => void snapshot.refetch()}
      />
    )
  if (!snapshot.data) return <SkeletonLine />
  const s = snapshot.data
  const { who, what } = sentence(s)
  return (
    <section className="space-y-3" aria-label={t('detail.title')}>
      <div className="space-y-1">
        <h2
          className="text-sm font-medium wrap-anywhere focus-visible:outline-2 focus-visible:outline-ring"
          tabIndex={-1}
          ref={heading}
        >
          {who}: {what}
        </h2>
        <p className="text-xs text-muted-foreground">
          <time dateTime={s.at}>{formatDateTime(new Date(s.at))}</time>
        </p>
        <LabelEditor id={id} label={s.label ?? ''} />
        {s.causes?.length ? <Causes causes={s.causes} /> : null}
        {s.warnings?.length ? (
          <ul className="text-xs text-tone-warning">
            {s.warnings.map((w) => (
              <li key={w} className="wrap-anywhere">
                {t('detail.warning', { message: w })}
              </li>
            ))}
          </ul>
        ) : null}
      </div>
      <div className="flex flex-wrap gap-2">
        <Button
          type="button"
          size="sm"
          onClick={() => {
            onRestore({ snapshotId: id, resources: [] })
          }}
        >
          {t('detail.restoreAll')}
        </Button>
        <Button type="button" size="sm" variant="ghost" onClick={onClose}>
          {t('detail.close')}
        </Button>
      </div>
      <Tabs
        value={tab}
        onValueChange={(v) => {
          onTab(v === 'now' ? 'now' : 'change')
        }}
      >
        <TabsList>
          <TabsTrigger value="change">{t('detail.thisChange')}</TabsTrigger>
          <TabsTrigger value="now">{t('detail.withNow')}</TabsTrigger>
        </TabsList>
        <TabsContent value="change">
          {previous.isError ? (
            <LoadError
              title={t('detail.diffFailed')}
              error={previous.error}
              onRetry={() => void previous.refetch()}
            />
          ) : previous.data === undefined ? (
            <SkeletonLine />
          ) : previous.data === null ? (
            <p className="text-sm text-muted-foreground">
              {t('detail.firstPoint')}
            </p>
          ) : (
            <Diff
              from={previous.data}
              to={id}
              emptyText={t('detail.noDifference')}
              onRestore={restoreFrom(previous.data)}
            />
          )}
        </TabsContent>
        <TabsContent value="now">
          <Diff
            from={id}
            to="now"
            emptyText={t('detail.sameAsNow')}
            onRestore={restoreFrom(id)}
          />
        </TabsContent>
      </Tabs>
    </section>
  )
}

// ref: 63d6ac9f21ca
