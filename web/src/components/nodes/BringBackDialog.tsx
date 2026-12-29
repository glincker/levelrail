import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { startNodeMove, waitForNodeMove } from '../../queries/nodeMoves'
import {
  nodeKeys,
  uncordonNode,
  useNodeListOptional,
} from '../../queries/nodes'
import { appKeys } from '../../queries/apps'
import { databaseKeys } from '../../queries/databases'
import type { NodeDrain } from '../../types/nodeMoves'
import { checkItem, drainedItems, type BringBackItem } from './bringBackPlan'

export function BringBackDialog({
  drain,
  onClose,
}: {
  drain: NodeDrain
  onClose: () => void
}) {
  const { t } = useTranslation('nodes')
  const queryClient = useQueryClient()
  const node = useNodeListOptional().data?.find((n) => n.id === drain.node_id)
  const cordoned = node?.schedulable === false
  const [running, setRunning] = useState(false)
  const [done, setDone] = useState<string[]>([])
  const [outcome, setOutcome] = useState('')
  const abort = useRef(new AbortController())
  useEffect(() => {
    const controller = new AbortController()
    abort.current = controller
    return () => {
      controller.abort()
    }
  }, [])

  // Never cached: a verdict is only worth showing while it is current.
  const plan = useQuery({
    queryKey: ['node-bring-back', drain.id, cordoned],
    queryFn: async () => {
      const items: BringBackItem[] = []
      for (const item of drainedItems(drain)) {
        items.push(await checkItem(item, cordoned))
      }
      return items
    },
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  })
  const moves = (plan.data ?? []).filter((i) => !i.skip)

  const run = async () => {
    setRunning(true)
    const signal = abort.current.signal
    const finished: string[] = []
    let current: BringBackItem | undefined
    try {
      if (cordoned) await uncordonNode(drain.node_id)
      for (const item of moves) {
        current = item
        const fresh = await checkItem(item, false)
        if (fresh.skip) throw new Error(t(`bringBack.skip.${fresh.skip}`))
        const started = await startNodeMove(item.kind, item.name, item.to)
        const ended = await waitForNodeMove(queryClient, started, signal)
        if (ended.status !== 'succeeded') {
          throw new Error(ended.error ?? ended.status)
        }
        finished.push(item.name)
        setDone([...finished])
      }
      setOutcome(t('bringBack.finished', { count: finished.length }))
    } catch (err) {
      if (signal.aborted) return
      const left = moves
        .filter((i) => !finished.includes(i.name))
        .map((i) => i.name)
      setOutcome(
        t('bringBack.stopped', {
          name: current?.name ?? node?.id ?? drain.node_id,
          error: err instanceof Error ? err.message : '',
          left: left.join(', '),
        }),
      )
    }
    setRunning(false)
    for (const queryKey of [nodeKeys.all, appKeys.all, databaseKeys.all]) {
      void queryClient.invalidateQueries({ queryKey })
    }
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open && !running) onClose()
      }}
      size="md"
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('bringBack.title')}</DialogTitle>
          <DialogDescription>{t('bringBack.description')}</DialogDescription>
        </ModalHeader>
        {plan.isPending ? (
          <p role="status" className="text-sm text-muted-foreground">
            {t('bringBack.checking')}
          </p>
        ) : plan.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {plan.error.message}
          </p>
        ) : (
          <ul className="max-h-64 divide-y divide-border overflow-auto rounded-md border border-border text-sm">
            {plan.data.map((item) => (
              <li
                key={`${item.kind}:${item.name}`}
                className="flex flex-wrap justify-between gap-2 px-3 py-1.5"
              >
                <span className="font-medium break-all">{item.name}</span>
                <span className="text-muted-foreground">
                  {done.includes(item.name)
                    ? t('bringBack.moved')
                    : item.skip
                      ? (item.detail ?? t(`bringBack.skip.${item.skip}`))
                      : t(
                          item.stateful
                            ? 'bringBack.willCopy'
                            : 'bringBack.willMove',
                        )}
                </span>
              </li>
            ))}
          </ul>
        )}
        <p role="status" className="text-sm text-foreground">
          {outcome}
        </p>
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            disabled={running}
            onClick={onClose}
          >
            {t('bringBack.close')}
          </Button>
          {outcome ? null : (
            <Button
              type="button"
              disabled={running || moves.length === 0}
              onClick={() => {
                void run()
              }}
            >
              {running
                ? t('bringBack.moving')
                : t('bringBack.confirm', { count: moves.length })}
            </Button>
          )}
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

// ref: e3e641bd83c4
