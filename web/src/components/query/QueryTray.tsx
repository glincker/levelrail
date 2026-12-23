import { useId, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ArrowDownGlassIcon,
  ArrowUpGlassIcon,
  SaveGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import {
  useCreateDashboard,
  useDashboards,
  useUpdateDashboard,
} from '@/queries/customDashboards'
import {
  asRangeKey,
  mergeBlocks,
  moveBlock,
  writableDashboards,
  type PinnedBlock,
} from '@/queries/queryBlocks'

const NEW = ''

function blockLabel(b: PinnedBlock, t: (k: string) => string): string {
  const name = b.target?.name ?? ''
  return b.type === 'metric_chart'
    ? `${name} / ${b.metric ?? ''}`
    : `${name} / ${t('blocks.changesShort')}`
}

/** QueryTray holds pinned blocks: reorder, remove, then save into a new or existing dashboard. */
export function QueryTray({
  blocks,
  since,
  onChange,
}: {
  blocks: PinnedBlock[]
  since: string
  onChange: (next: PinnedBlock[]) => void
}) {
  const { t } = useTranslation('query')
  const id = useId()
  const dashboards = writableDashboards(useDashboards().data)
  const create = useCreateDashboard()
  const update = useUpdateDashboard()
  const [target, setTarget] = useState(NEW)
  const [name, setName] = useState(() => t('tray.defaultName'))
  const [saved, setSaved] = useState<string | null>(null)
  const busy = create.isPending || update.isPending
  const failed = create.isError || update.isError
  const existing = dashboards.find((d) => d.id === target)

  function done(boardId: string) {
    setSaved(boardId)
    onChange([])
  }

  function save() {
    setSaved(null)
    if (existing) {
      update.mutate(
        {
          id: existing.id,
          body: {
            scope: existing.scope,
            project_id: existing.project_id,
            is_default: existing.is_default,
            doc: {
              ...existing.doc,
              widgets: mergeBlocks(existing.doc.widgets, blocks),
            },
          },
        },
        { onSuccess: () => done(existing.id) },
      )
      return
    }
    create.mutate(
      {
        scope: 'user',
        doc: {
          version: 1,
          name: name.trim(),
          time_range: asRangeKey(since),
          widgets: mergeBlocks([], blocks),
        },
      },
      { onSuccess: (d) => done(d.id) },
    )
  }

  if (blocks.length === 0) {
    return saved ? (
      <p role="status" className="text-sm text-muted-foreground">
        {t('tray.saved')}{' '}
        <Link
          to="/dashboards"
          search={{ board: saved }}
          className="font-medium text-foreground underline underline-offset-2"
        >
          {t('tray.view')}
        </Link>
      </p>
    ) : null
  }

  return (
    <section
      aria-label={t('tray.title')}
      className="flex flex-col gap-2 rounded-glinr-group border border-border p-3"
    >
      <h2 className="text-sm font-medium">{t('tray.title')}</h2>
      <ol className="flex flex-col gap-1 text-sm">
        {blocks.map((b, i) => (
          <li key={b.key} className="flex items-center gap-2">
            <span className="flex-1 font-mono text-xs">{blockLabel(b, t)}</span>
            <Button
              size="icon"
              variant="ghost"
              disabled={i === 0}
              aria-label={t('tray.up')}
              onClick={() => onChange(moveBlock(blocks, b.key, -1))}
            >
              <ArrowUpGlassIcon size="1.4em" aria-hidden="true" />
            </Button>
            <Button
              size="icon"
              variant="ghost"
              disabled={i === blocks.length - 1}
              aria-label={t('tray.down')}
              onClick={() => onChange(moveBlock(blocks, b.key, 1))}
            >
              <ArrowDownGlassIcon size="1.4em" aria-hidden="true" />
            </Button>
            <Button
              size="icon"
              variant="ghost"
              aria-label={t('tray.remove')}
              onClick={() => onChange(blocks.filter((x) => x.key !== b.key))}
            >
              <TrashGlassIcon size="1.4em" aria-hidden="true" />
            </Button>
          </li>
        ))}
      </ol>
      <div className="flex flex-wrap items-end gap-3">
        <label
          htmlFor={`${id}-to`}
          className="flex flex-col gap-1 text-sm text-muted-foreground"
        >
          {t('tray.saveTo')}
          <NativeSelect
            id={`${id}-to`}
            value={target}
            onChange={(e) => setTarget(e.target.value)}
          >
            <option value={NEW}>{t('tray.newDashboard')}</option>
            {dashboards.map((d) => (
              <option key={d.id} value={d.id}>
                {d.name}
              </option>
            ))}
          </NativeSelect>
        </label>
        {existing ? null : (
          <label
            htmlFor={`${id}-name`}
            className="flex flex-col gap-1 text-sm text-muted-foreground"
          >
            {t('tray.name')}
            <Input
              id={`${id}-name`}
              value={name}
              onChange={(e) => setName(e.target.value)}
              className="w-56"
            />
          </label>
        )}
        <Button
          disabled={busy || (!existing && name.trim() === '')}
          onClick={save}
        >
          <SaveGlassIcon size="1.4em" aria-hidden="true" />
          {t('tray.save')}
        </Button>
      </div>
      {failed ? (
        <p role="alert" className="text-sm text-tone-danger">
          {t('tray.error')}
        </p>
      ) : null}
    </section>
  )
}

// ref: fff93d71d37d
