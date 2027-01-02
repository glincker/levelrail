import { formatDateTime } from '@/lib/formatDate'
import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TerminalGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { useIsRoot } from '../../hooks/useIsRoot'
import { ApiError } from '../../lib/apiError'
import {
  useDeleteTerminalRecording,
  useTerminalRecordings,
  type TerminalRecordingList,
} from '../../queries/terminalRecordings'
import { LoadError } from '../LoadError'

// xterm loads only when someone opens a replay.
const TerminalReplay = lazy(() =>
  import('./TerminalReplay').then((m) => ({ default: m.TerminalReplay })),
)

// Renders nothing for callers who may not replay, or when there is nothing to show.
export function TerminalRecordings({ name }: { name: string }) {
  const list = useTerminalRecordings(name)
  const data = list.data
  if (!data && list.isError) {
    const forbidden =
      list.error instanceof ApiError && list.error.status === 403
    return forbidden ? null : (
      <Suspense fallback={null}>
        <RecordingsError
          error={list.error}
          onRetry={() => void list.refetch()}
        />
      </Suspense>
    )
  }
  if (!data?.recordings || (!data.enabled && data.recordings.length === 0)) {
    return null
  }
  return (
    <Suspense fallback={null}>
      <RecordingsCard name={name} data={data} />
    </Suspense>
  )
}

function RecordingsError({
  error,
  onRetry,
}: {
  error: unknown
  onRetry: () => void
}) {
  const { t } = useTranslation('terminalRecording')
  return <LoadError title={t('title')} error={error} onRetry={onRetry} />
}

function RecordingsCard({
  name,
  data,
}: {
  name: string
  data: TerminalRecordingList
}) {
  const { t } = useTranslation('terminalRecording')
  const isRoot = useIsRoot()
  const remove = useDeleteTerminalRecording(name)
  const [open, setOpen] = useState<string | null>(null)
  const [confirming, setConfirming] = useState<string | null>(null)

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <TerminalGlassIcon className="size-5" />
          {t('title')}
        </CardTitle>
        <CardDescription>{t('description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        {data.recordings.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('empty')}</p>
        ) : null}
        <ul className="space-y-2">
          {data.recordings.map((r) => (
            <li key={r.id} className="space-y-2 rounded-md border p-3">
              <div className="flex flex-wrap items-center gap-2 text-sm">
                <span>{formatDateTime(r.started_at)}</span>
                <span className="text-muted-foreground">{r.actor}</span>
                {r.command ? (
                  <code className="break-all text-xs">{r.command}</code>
                ) : null}
                <Badge variant={r.state === 'complete' ? 'success' : 'muted'}>
                  {t(`state.${r.state}`)}
                </Badge>
                <span className="text-muted-foreground">
                  {t('size', { kb: Math.ceil(r.bytes / 1024) })}
                </span>
                <span className="ml-auto flex gap-2">
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    aria-expanded={open === r.id}
                    onClick={() => setOpen(open === r.id ? null : r.id)}
                  >
                    {open === r.id ? t('close') : t('replay')}
                  </Button>
                  {isRoot ? (
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={remove.isPending}
                      onClick={() => {
                        if (confirming !== r.id) {
                          setConfirming(r.id)
                          return
                        }
                        setConfirming(null)
                        remove.mutate(r.id)
                      }}
                    >
                      {confirming === r.id ? t('confirmDelete') : t('delete')}
                    </Button>
                  ) : null}
                </span>
              </div>
              {open === r.id ? (
                <Suspense fallback={<Skeleton className="h-64 w-full" />}>
                  <TerminalReplay name={name} id={r.id} />
                </Suspense>
              ) : null}
            </li>
          ))}
        </ul>
        {remove.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {t('deleteFailed')} {remove.error.message}
          </p>
        ) : null}
      </CardContent>
    </Card>
  )
}
