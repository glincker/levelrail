import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { TruncatedText } from '@/components/ui/TruncatedText'
import {
  errorFleetKeys,
  setFleetErrorStatusInChunks,
  type ErrorStatusItem,
  type ErrorStatusResponse,
} from '../../queries/errorsFleet'

// Keeps the plan short enough to render without virtualizing.
const ROWS_SHOWN = 50

/** Shows the server's plan with each old status, applies it, and offers undo. */
export default function FleetStatusDialog({
  items,
  chunkSize,
  onClose,
}: {
  /** Each item carries the status the list showed and the one asked for. */
  items: ErrorStatusItem[]
  /** The server's limit for one request. */
  chunkSize?: number
  onClose: () => void
}) {
  const { t } = useTranslation('errorsFleet')
  const client = useQueryClient()
  const [asked] = useState(items)
  const [applied, setApplied] = useState<ErrorStatusResponse | null>(null)
  const [undone, setUndone] = useState(false)

  const plan = useQuery({
    // Outside errorFleetKeys, so the change's own invalidation does not re-plan.
    queryKey: ['errorsFleetPlan', asked],
    queryFn: () => setFleetErrorStatusInChunks(asked, true, chunkSize),
    gcTime: 0,
    staleTime: Infinity,
  })
  const change = useMutation({
    mutationFn: (v: { items: ErrorStatusItem[]; undo: boolean }) =>
      setFleetErrorStatusInChunks(v.items, false, chunkSize),
    onSuccess: (out, v) => {
      // A half done undo keeps what was not sent, so it can be tried again.
      const rest = v.undo && out.error ? (out.unsent ?? []) : null
      setApplied(rest ? { ...out, undo: rest } : out)
      setUndone(v.undo && !rest)
    },
    // A later part can fail after earlier ones applied, so lists are reread either way.
    onSettled: () => {
      void client.invalidateQueries({ queryKey: errorFleetKeys.all })
      void client.invalidateQueries({ queryKey: ['errors'] })
    },
  })

  const shown = applied ?? plan.data
  const results = shown?.results ?? []
  // Only what the plan shows as changing is sent, with the status it showed.
  const sendable = asked.filter((i) =>
    plan.data?.results.some(
      (r) =>
        r.app === i.app &&
        r.fingerprint === i.fingerprint &&
        r.state === 'would',
    ),
  )
  const undo = applied && !undone ? (applied.undo ?? []) : []
  const done = results.filter((r) => r.state === 'done').length
  const failure = (change.error ?? plan.error)?.message ?? shown?.error

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open && !change.isPending) onClose()
      }}
      size="md"
      title={undone ? t('plan.undoTitle') : t('plan.title')}
      focusBody
    >
      <div className="grid gap-3 text-sm">
        {plan.isPending ? <ListSkeleton rows={3} /> : null}
        {plan.isError ? (
          <LoadError error={plan.error} onRetry={() => void plan.refetch()} />
        ) : failure ? (
          <Alert variant="destructive">
            <AlertDescription>
              {t('plan.failed', { message: failure })}
            </AlertDescription>
          </Alert>
        ) : null}
        {applied ? (
          <p role="status" className="font-medium">
            {t('plan.done', { count: done })}
            {results.length > done
              ? ` ${t('plan.skipped', { count: results.length - done })}`
              : ''}
          </p>
        ) : null}
        <ul className="grid max-h-64 gap-2 overflow-y-auto">
          {results.slice(0, ROWS_SHOWN).map((r) => (
            <li key={`${r.app}/${r.fingerprint}`} className="min-w-0">
              <TruncatedText text={r.title || r.fingerprint} />
              <span className="block text-xs text-muted-foreground">
                {r.app}
                {r.from
                  ? ` · ${t('plan.change', {
                      from: t(`filters.${r.from}`),
                      to: t(`filters.${r.to}`),
                    })}`
                  : ''}
                {` · ${t(`state.${r.state}`)}`}
              </span>
            </li>
          ))}
        </ul>
        {results.length > ROWS_SHOWN ? (
          <p className="text-muted-foreground">
            +{results.length - ROWS_SHOWN}
          </p>
        ) : null}
        <ModalFooter>
          {undo.length > 0 ? (
            <Button
              type="button"
              writeAction
              variant="outline"
              disabled={change.isPending}
              onClick={() => change.mutate({ items: undo, undo: true })}
            >
              {t('plan.undo')}
            </Button>
          ) : null}
          <Button
            type="button"
            variant="outline"
            disabled={change.isPending}
            onClick={onClose}
          >
            {t('plan.close')}
          </Button>
          {!applied ? (
            <Button
              type="button"
              writeAction
              disabled={sendable.length === 0 || change.isPending}
              onClick={() => change.mutate({ items: sendable, undo: false })}
            >
              {t('plan.confirm', { count: sendable.length })}
            </Button>
          ) : null}
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

// ref: 80abacd52017
