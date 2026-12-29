import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import { cordonNode, nodeKeys, uncordonNode } from '../../queries/nodes'
import {
  createNodeMaintenance,
  DEFAULT_MAINTENANCE_MS,
  nodeMaintenanceKeys,
  toLocalInput,
} from '../../queries/nodeMaintenance'
import type { NodeResource } from '../../types/nodeDetail'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useAbilities } from '@/hooks/useAbilities'

// One server at a time, so each gets its own result and one failure stops nothing else.
export default function NodesBulkDialog({
  nodes,
  onClose,
}: {
  nodes: NodeResource[]
  onClose: () => void
}) {
  const { t } = useTranslation('nodes')
  const queryClient = useQueryClient()
  const [picked, setPicked] = useState<ReadonlySet<string>>(() => new Set())
  const [results, setResults] = useState<ReadonlyMap<string, string>>(
    () => new Map(),
  )
  const [running, setRunning] = useState(false)
  const { t: tm } = useTranslation('nodeMaintenance')
  const { can } = useAbilities()
  const ids = useId()
  const [start, setStart] = useState(() => toLocalInput(new Date()))
  const [end, setEnd] = useState(() =>
    toLocalInput(new Date(Date.now() + DEFAULT_MAINTENANCE_MS)),
  )
  const [reason, setReason] = useState('')

  const run = async (action: (id: string) => Promise<unknown>) => {
    setRunning(true)
    const next = new Map<string, string>()
    for (const id of picked) {
      try {
        await action(id)
        next.set(id, t('bulk.done'))
      } catch (err) {
        const message = err instanceof Error ? err.message : String(err)
        next.set(id, t('bulk.failed', { message }))
      }
      setResults(new Map(next))
    }
    setRunning(false)
    void queryClient.invalidateQueries({ queryKey: nodeKeys.all })
    void queryClient.invalidateQueries({ queryKey: nodeMaintenanceKeys.all })
  }

  const schedule = () =>
    run((id) =>
      createNodeMaintenance(id, {
        starts_at: new Date(start).toISOString(),
        ends_at: new Date(end).toISOString(),
        reason: reason.trim(),
        weekly: false,
        drain: false,
      }),
    )

  const toggle = (id: string, on: boolean) => {
    setResults(new Map())
    setPicked((prev) => {
      const next = new Set(prev)
      if (on) next.add(id)
      else next.delete(id)
      return next
    })
  }
  const allOn = nodes.length > 0 && picked.size === nodes.length

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open && !running) onClose()
      }}
      size="md"
      title={t('bulk.title')}
      subtitle={t('bulk.description')}
      focusBody
    >
      <div className="grid gap-3">
        <label className="flex items-center gap-2 text-sm font-medium">
          <Checkbox
            checked={allOn}
            disabled={running}
            onCheckedChange={(on) => {
              setResults(new Map())
              setPicked(new Set(on ? nodes.map((n) => n.id) : []))
            }}
          />
          {t('bulk.selectAll')}
        </label>
        <ul className="max-h-72 divide-y divide-border overflow-auto rounded-md border border-border text-sm">
          {nodes.map((n) => (
            <li key={n.id} className="px-3 py-1.5">
              <label className="flex flex-wrap items-center gap-2">
                <Checkbox
                  checked={picked.has(n.id)}
                  disabled={running}
                  onCheckedChange={(on) => {
                    toggle(n.id, on)
                  }}
                />
                <TruncatedText
                  as="span"
                  text={n.name}
                  className="min-w-0 flex-1"
                />
                {results.has(n.id) ? (
                  <span role="status" className="text-muted-foreground">
                    {results.get(n.id)}
                  </span>
                ) : null}
              </label>
            </li>
          ))}
        </ul>
        {can('root') ? (
          <div className="flex flex-wrap items-end gap-3 border-t border-border pt-3">
            <div className="flex flex-col gap-1">
              <Label htmlFor={`${ids}-start`}>{tm('start')}</Label>
              <Input
                id={`${ids}-start`}
                type="datetime-local"
                value={start}
                disabled={running}
                onChange={(e) => {
                  setStart(e.target.value)
                }}
              />
            </div>
            <div className="flex flex-col gap-1">
              <Label htmlFor={`${ids}-end`}>{tm('end')}</Label>
              <Input
                id={`${ids}-end`}
                type="datetime-local"
                value={end}
                disabled={running}
                onChange={(e) => {
                  setEnd(e.target.value)
                }}
              />
            </div>
            <div className="flex min-w-40 flex-1 flex-col gap-1">
              <Label htmlFor={`${ids}-reason`}>{tm('reason')}</Label>
              <Input
                id={`${ids}-reason`}
                value={reason}
                placeholder={tm('phReason')}
                disabled={running}
                onChange={(e) => {
                  setReason(e.target.value)
                }}
              />
            </div>
            <Button
              type="button"
              variant="outline"
              disabled={running || picked.size === 0 || !start || !end}
              onClick={() => {
                void schedule()
              }}
            >
              {tm('bulkSchedule')}
            </Button>
            {picked.size > 1 ? (
              <p className="w-full text-sm text-tone-warning">
                {tm('bulkOverlap')}
              </p>
            ) : null}
          </div>
        ) : null}
        <ModalFooter>
          <Button
            type="button"
            variant="ghost"
            disabled={running}
            onClick={onClose}
          >
            {t('bulk.close')}
          </Button>
          <Button
            type="button"
            variant="outline"
            disabled={running || picked.size === 0}
            onClick={() => {
              void run(uncordonNode)
            }}
          >
            {t('bulk.uncordon')}
          </Button>
          <Button
            type="button"
            disabled={running || picked.size === 0}
            onClick={() => {
              void run(cordonNode)
            }}
          >
            {t('bulk.cordon')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

// ref: db7c4a14af2f
