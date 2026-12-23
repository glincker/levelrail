import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { NativeSelect } from '@/components/ui/native-select'
import { RoleGate } from '@/components/ui/RoleGate'
import { SectionCard } from '@/components/ui/section-card'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  TABLE_NUMERIC,
} from '@/components/ui/table'
import { formatTime } from '@/lib/formatDate'
import { ApiErrorAlert } from '../ApiErrorAlert'
import { ApiError, isDemoFinalError } from '../../lib/apiError'
import { visibleText } from '../../lib/visibleText'
import {
  useRequestCapture,
  useStartCapture,
  useStopCapture,
} from '../../queries/requestCapture'
import type {
  CapturedSummary,
  RequestCapture,
} from '../../types/requestCapture'
import { RequestDetailSheet } from './RequestDetailSheet'
import { RequestStatusBadge } from './RequestStatusBadge'
import { ClipReveal } from '@/components/ui/ClipReveal'

// Choices only; the server enforces its own maximum. 0 is the configured default.
const DURATIONS = [0, 5, 30, 60] as const

type Phase = 'off' | 'active' | 'expired'

function useSecondsLeft(
  expiresAt: string | undefined,
  active: boolean,
  fetchedAt: number,
) {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!active) return
    const id = window.setInterval(() => {
      setNow(Date.now())
    }, 1000)
    return () => {
      window.clearInterval(id)
    }
  }, [active])
  if (!active || !expiresAt) return 0
  // The tick can lag a fresh response, so never count from before it arrived.
  const from = Math.max(now, fetchedAt)
  return Math.max(0, Math.ceil((Date.parse(expiresAt) - from) / 1000))
}

function clock(seconds: number): string {
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`
}

function phaseOf(data: RequestCapture, secondsLeft: number): Phase {
  if (data.capture.active && secondsLeft > 0) return 'active'
  return data.capture.expires_at ? 'expired' : 'off'
}

function RequestTable({
  requests,
  onOpen,
}: {
  requests: CapturedSummary[]
  onOpen: (id: string) => void
}) {
  const { t } = useTranslation('requestInspector')
  return (
    <Table density="compact" containerClassName="max-h-96 overflow-y-auto">
      <TableHeader>
        <TableRow>
          <TableHead>{t('table.method')}</TableHead>
          <TableHead>{t('table.path')}</TableHead>
          <TableHead>{t('table.status')}</TableHead>
          <TableHead className={TABLE_NUMERIC}>{t('table.duration')}</TableHead>
          <TableHead className="max-sm:hidden">{t('table.time')}</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {requests.map((r) => (
          <TableRow key={r.id}>
            <TableCell className="font-mono text-xs">{r.method}</TableCell>
            <TableCell className="w-full max-w-0 min-w-32">
              <button
                type="button"
                aria-haspopup="dialog"
                onClick={() => {
                  onOpen(r.id)
                }}
                className="flex w-full items-center gap-1.5 rounded text-left font-mono text-xs outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring"
              >
                <span className="truncate">
                  <ClipReveal text={visibleText(r.path)} />
                  {visibleText(r.path)}
                </span>
                {r.replayed ? (
                  <Badge variant="muted">{t('table.replayed')}</Badge>
                ) : null}
              </button>
            </TableCell>
            <TableCell>
              <RequestStatusBadge status={r.status} />
            </TableCell>
            <TableCell className={`${TABLE_NUMERIC} text-xs`}>
              {t('ms', { value: Math.round(r.duration_ms) })}
            </TableCell>
            <TableCell className="text-xs text-muted-foreground max-sm:hidden">
              {formatTime(r.at)}
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

/** Time limited capture of the requests hitting one app, with masked detail and replay. */
export function RequestInspectorCard({ name }: { name: string }) {
  const { t } = useTranslation('requestInspector')
  const query = useRequestCapture(name)
  const start = useStartCapture(name)
  const stop = useStopCapture(name)
  const [minutes, setMinutes] = useState(0)
  const [openId, setOpenId] = useState<string | null>(null)
  const { data, error } = query
  const secondsLeft = useSecondsLeft(
    data?.capture.expires_at,
    data?.capture.active ?? false,
    query.dataUpdatedAt,
  )
  const phase = data ? phaseOf(data, secondsLeft) : null
  const denied =
    error instanceof ApiError &&
    error.status === 403 &&
    !isDemoFinalError(error)
  const requests = data?.requests ?? []
  const open = requests.find((r) => r.id === openId) ?? null
  const failure = start.error ?? stop.error

  const actions =
    phase === null || denied ? null : (
      <>
        {phase === 'active' ? (
          <Badge variant="success" role="timer" className="tabular-nums">
            {t('timeLeft', { time: clock(secondsLeft) })}
          </Badge>
        ) : (
          <NativeSelect
            aria-label={t('duration.label')}
            value={String(minutes)}
            className="w-auto"
            onChange={(e) => {
              setMinutes(Number(e.target.value))
            }}
          >
            {DURATIONS.map((m) => (
              <option key={m} value={m}>
                {m === 0
                  ? t('duration.default')
                  : t('duration.minutes', { count: m })}
              </option>
            ))}
          </NativeSelect>
        )}
        {phase !== 'off' ? (
          <RoleGate ability="write:sensitive">
            <Button
              type="button"
              size="sm"
              variant="outline"
              writeAction
              disabled={stop.isPending}
              title={t('stopHint')}
              onClick={() => {
                setOpenId(null)
                start.reset()
                stop.mutate()
              }}
            >
              {t(phase === 'active' ? 'stop' : 'discard')}
            </Button>
          </RoleGate>
        ) : null}
        {phase !== 'active' ? (
          <RoleGate ability="write:sensitive">
            <Button
              type="button"
              size="sm"
              writeAction
              disabled={start.isPending}
              onClick={() => {
                stop.reset()
                start.mutate(minutes * 60)
              }}
            >
              {t(phase === 'expired' ? 'startAgain' : 'start')}
            </Button>
          </RoleGate>
        ) : null}
      </>
    )

  return (
    <SectionCard title={t('title')} actions={actions}>
      <div className="space-y-2">
        {denied ? (
          <Alert variant="info">
            <AlertDescription>{t('state.noPermission')}</AlertDescription>
          </Alert>
        ) : error ? (
          <ApiErrorAlert error={error} />
        ) : !data ? (
          <div role="status" aria-label={t('loading')}>
            <Skeleton className="h-10 w-full" />
          </div>
        ) : (
          <p role="status" className="text-sm text-muted-foreground">
            {phase === 'off'
              ? t('state.off')
              : phase === 'expired'
                ? t('state.expired')
                : requests.length === 0
                  ? t('state.waiting')
                  : t('state.capturing', { count: requests.length })}
            {data.capture.dropped > 0
              ? ` ${t('state.dropped', { count: data.capture.dropped })}`
              : ''}
          </p>
        )}
        {failure ? <ApiErrorAlert error={failure} /> : null}
        {!denied && requests.length > 0 ? (
          <RequestTable requests={requests} onOpen={setOpenId} />
        ) : null}
      </div>
      <RequestDetailSheet
        app={name}
        summary={open}
        onClose={() => {
          setOpenId(null)
        }}
      />
    </SectionCard>
  )
}

// ref: dd3f9d025c56
