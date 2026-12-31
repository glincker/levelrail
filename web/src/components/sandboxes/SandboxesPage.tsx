import { useEffect, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { FlaskConicalGlassIcon } from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { formatDateTime } from '@/lib/formatDate'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { CopyButton } from '@/components/ui/copy-button'
import { EmptyState } from '@/components/ui/empty-state'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { StatusBadge } from '@/components/ui/status-badge'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { toast } from '@/components/ui/toast'
import { useCanDeploy } from '../../hooks/useCanDeploy'
import {
  useDeleteSandbox,
  useExtendSandbox,
  useSandboxes,
  type Sandbox,
} from '../../queries/sandboxes'
import { CreateSandboxDialog } from './CreateSandboxDialog'

const COUNTDOWN_TICK_MS = 30_000
const SECONDS_PER_HOUR = 3600
const MS_PER_MINUTE = 60_000
const VISIBLE_APPS = 3

function useNow(): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const id = window.setInterval(() => {
      setNow(Date.now())
    }, COUNTDOWN_TICK_MS)
    return () => {
      window.clearInterval(id)
    }
  }, [])
  return now
}

// Whole minutes left, never negative; the label picks days, hours or minutes.
function remainingMinutes(expiresAt: string, now: number): number {
  return Math.max(0, Math.floor((Date.parse(expiresAt) - now) / MS_PER_MINUTE))
}

function Countdown({ expiresAt, now }: { expiresAt: string; now: number }) {
  const t = useUntypedNamespaceT('sandboxes')
  const mins = remainingMinutes(expiresAt, now)
  if (mins === 0) return <span>{t('expired')}</span>
  const hours = Math.floor(mins / 60)
  const label =
    hours >= 24
      ? t('left.days', { days: Math.floor(hours / 24), hours: hours % 24 })
      : hours >= 1
        ? t('left.hours', { hours, minutes: mins % 60 })
        : t('left.minutes', { minutes: mins })
  return <span title={formatDateTime(expiresAt)}>{label}</span>
}

function AppLinks({
  sandbox,
  canWrite,
}: {
  sandbox: Sandbox
  canWrite: boolean
}) {
  const t = useUntypedNamespaceT('sandboxes')
  // Expiry removes the apps, so links would lead nowhere.
  if (sandbox.status === 'expired' || sandbox.apps.length === 0) return null
  // A failed build's reason is in the app's deploy history.
  const to = sandbox.status === 'failed' ? '/apps/$name/deploys' : '/apps/$name'
  const list = (names: string[]) => (
    <ul className="space-y-0.5">
      {names.map((name) => (
        <li key={name}>
          <Link
            to={to}
            params={{ name }}
            className="text-xs underline-offset-2 hover:underline"
          >
            {name}
          </Link>
          {sandbox.status === 'ready' ? (
            <span className="ml-2 inline-flex items-center gap-1 align-middle">
              <Link
                to="/apps/$name/logs"
                params={{ name }}
                aria-label={t('logsFor', { name })}
                className="text-xs text-muted-foreground underline-offset-2 hover:underline"
              >
                {t('logs')}
              </Link>
              {canWrite ? (
                <CopyButton
                  value={`levelrail-cli apps exec ${name} --interactive`}
                  size="icon-sm"
                  variant="ghost"
                  aria-label={t('connectFor', { name })}
                  title={t('connectFor', { name })}
                />
              ) : null}
            </span>
          ) : null}
        </li>
      ))}
    </ul>
  )
  const rest = sandbox.apps.slice(VISIBLE_APPS)
  return (
    <div className="whitespace-normal wrap-anywhere">
      {list(sandbox.apps.slice(0, VISIBLE_APPS))}
      {rest.length > 0 ? (
        <details>
          <summary className="cursor-pointer text-xs text-muted-foreground">
            +{rest.length}
          </summary>
          {list(rest)}
        </details>
      ) : null}
    </div>
  )
}

function ExtendDialog({
  sandbox,
  onClose,
}: {
  sandbox: Sandbox
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('sandboxes')
  const extend = useExtendSandbox()
  const [hours, setHours] = useState('1')
  const value = Number(hours)
  const valid = Number.isFinite(value) && value > 0
  return (
    <ConfirmDialog
      open
      onOpenChange={(o) => {
        if (!o) onClose()
      }}
      title={t('extend.title', { name: sandbox.name })}
      description={t('extend.description')}
      confirmLabel={t('extend.confirm')}
      pendingLabel={t('extend.pending')}
      pending={extend.isPending}
      confirmDisabled={!valid}
      error={extend.isError ? extend.error.message : null}
      onConfirm={() => {
        extend.mutate(
          {
            id: sandbox.id,
            ttl_seconds: Math.round(value * SECONDS_PER_HOUR),
          },
          { onSuccess: onClose },
        )
      }}
    >
      <Field>
        <FieldLabel htmlFor="sb-extend-hours">{t('extend.hours')}</FieldLabel>
        <Input
          id="sb-extend-hours"
          type="number"
          min={0}
          step="any"
          inputMode="decimal"
          value={hours}
          onChange={(e) => {
            setHours(e.target.value)
          }}
        />
      </Field>
    </ConfirmDialog>
  )
}

function DeleteDialog({
  sandbox,
  onClose,
}: {
  sandbox: Sandbox
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('sandboxes')
  const del = useDeleteSandbox()
  return (
    <ConfirmDialog
      open
      onOpenChange={(o) => {
        if (!o) onClose()
      }}
      tone="destructive"
      title={t('delete.title', { name: sandbox.name })}
      consequences={[t('delete.consequence')]}
      confirmLabel={t('delete.confirm')}
      pendingLabel={t('delete.pending')}
      pending={del.isPending}
      error={del.isError ? del.error.message : null}
      onConfirm={() => {
        del.mutate(sandbox.id, { onSuccess: onClose })
      }}
    />
  )
}

function DeleteFinishedDialog({
  ids,
  onClose,
}: {
  ids: string[]
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('sandboxes')
  const del = useDeleteSandbox()
  const [running, setRunning] = useState(false)

  async function deleteAll() {
    setRunning(true)
    let failed = 0
    for (const id of ids) {
      try {
        await del.mutateAsync(id)
      } catch {
        failed += 1
      }
    }
    toast.add({
      title: t('bulk.result', { deleted: ids.length - failed, failed }),
      type: failed > 0 ? 'error' : 'success',
    })
    onClose()
  }

  return (
    <ConfirmDialog
      open
      onOpenChange={(o) => {
        if (!o && !running) onClose()
      }}
      tone="destructive"
      title={t('bulk.title', { count: ids.length })}
      consequences={[t('bulk.consequence')]}
      confirmLabel={t('bulk.confirm')}
      pendingLabel={t('bulk.pending')}
      pending={running}
      onConfirm={() => {
        void deleteAll()
      }}
    />
  )
}

export function SandboxesPage() {
  const t = useUntypedNamespaceT('sandboxes')
  const { data, isPending, isError, error } = useSandboxes()
  const canWrite = useCanDeploy()
  const now = useNow()
  const [extending, setExtending] = useState<Sandbox | null>(null)
  const [deleting, setDeleting] = useState<Sandbox | null>(null)
  const [query, setQuery] = useState('')
  const [clearing, setClearing] = useState<string[] | null>(null)
  const needle = query.trim().toLowerCase()
  // The list only refetches while building, so end rows when the countdown does.
  const rows = (data ?? [])
    .filter((s) => s.name.toLowerCase().includes(needle))
    .map((s): Sandbox =>
      remainingMinutes(s.expires_at, now) === 0
        ? { ...s, status: 'expired' }
        : s,
    )
  const finished = rows.filter(
    (s) => s.status === 'failed' || s.status === 'expired',
  )

  const columns: ResponsiveColumn<Sandbox>[] = [
    {
      id: 'name',
      header: t('col.name'),
      primary: true,
      cell: (s) => (
        <div>
          <span className="font-medium">{s.name}</span>
          <AppLinks sandbox={s} canWrite={canWrite} />
        </div>
      ),
    },
    {
      id: 'source',
      header: t('col.source'),
      priority: 2,
      cell: (s) => (
        <code className="text-xs">
          {s.source_app || s.source_environment_id}
        </code>
      ),
    },
    {
      id: 'ref',
      header: t('col.ref'),
      priority: 2,
      cell: (s) => <code className="text-xs">{s.ref}</code>,
    },
    {
      id: 'status',
      header: t('col.status'),
      cell: (s) => (
        <StatusBadge state={s.status} label={t(`status.${s.status}`)} />
      ),
    },
    {
      id: 'expires',
      header: t('col.expires'),
      cell: (s) => <Countdown expiresAt={s.expires_at} now={now} />,
    },
    {
      id: 'urls',
      header: t('col.urls'),
      priority: 3,
      cell: (s) =>
        s.urls.length === 0 ? (
          <span className="text-muted-foreground">{t('noUrls')}</span>
        ) : (
          <ul className="space-y-0.5">
            {s.urls.map((u) => (
              <li key={u}>
                <a
                  href={u}
                  target="_blank"
                  rel="noreferrer"
                  className="text-xs underline-offset-2 hover:underline"
                >
                  {u}
                </a>
              </li>
            ))}
          </ul>
        ),
    },
  ]

  return (
    <PageTemplate
      icon={<FlaskConicalGlassIcon size="1.4em" />}
      title={t('title')}
      description={t('description')}
      width="wide"
      actions={canWrite ? <CreateSandboxDialog /> : null}
    >
      {isPending ? (
        <TableSkeleton columnCount={5} />
      ) : isError ? (
        <p role="alert" className="text-destructive text-sm">
          {error.message}
        </p>
      ) : data.length === 0 ? (
        <EmptyState
          className="gap-2 border-0 bg-transparent py-4"
          icon={<FlaskConicalGlassIcon className="size-6" />}
          title={t('empty.title')}
          description={t('empty.description')}
          action={canWrite ? <CreateSandboxDialog /> : null}
        />
      ) : (
        <div className="space-y-3">
          <Input
            type="search"
            className="max-w-xs"
            aria-label={t('filter.label')}
            placeholder={t('filter.label')}
            value={query}
            onChange={(e) => {
              setQuery(e.target.value)
            }}
          />
          {canWrite && finished.length > 0 ? (
            <Button
              size="sm"
              variant="destructive"
              disabled={clearing !== null}
              onClick={() => {
                setClearing(finished.map((s) => s.id))
              }}
            >
              {t('bulk.action', { count: finished.length })}
            </Button>
          ) : null}
          {rows.length === 0 ? (
            <p role="status" className="text-sm text-muted-foreground">
              {t('filter.noMatch')}
            </p>
          ) : null}
          <ResponsiveTable
            rows={rows}
            columns={columns}
            getRowId={(s) => s.id}
            ariaLabel={t('title')}
            renderActions={(s) =>
              canWrite ? (
                <div className="flex items-center justify-end gap-2">
                  {s.status === 'failed' || s.status === 'expired' ? (
                    <CreateSandboxDialog
                      initial={{
                        source: s.source_app
                          ? `app:${s.source_app}`
                          : `environment:${s.source_environment_id}`,
                        ref: s.ref,
                      }}
                    />
                  ) : null}
                  {s.status !== 'expired' ? (
                    <Button
                      size="xs"
                      variant="outline"
                      onClick={() => {
                        setExtending(s)
                      }}
                    >
                      {t('extend.action')}
                    </Button>
                  ) : null}
                  <Button
                    size="xs"
                    variant="destructive"
                    onClick={() => {
                      setDeleting(s)
                    }}
                  >
                    {t('delete.action')}
                  </Button>
                </div>
              ) : null
            }
          />
        </div>
      )}
      {extending ? (
        <ExtendDialog
          sandbox={extending}
          onClose={() => {
            setExtending(null)
          }}
        />
      ) : null}
      {clearing ? (
        <DeleteFinishedDialog
          ids={clearing}
          onClose={() => {
            setClearing(null)
          }}
        />
      ) : null}
      {deleting ? (
        <DeleteDialog
          sandbox={deleting}
          onClose={() => {
            setDeleting(null)
          }}
        />
      ) : null}
    </PageTemplate>
  )
}

// ref: fde2e9805eb0
