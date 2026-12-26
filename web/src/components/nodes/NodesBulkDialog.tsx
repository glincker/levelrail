import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import { cordonNode, nodeKeys, uncordonNode } from '../../queries/nodes'
import type { NodeResource } from '../../types/nodeDetail'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { TruncatedText } from '@/components/ui/TruncatedText'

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
  }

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
                  className="min-w-0 flex-1 truncate"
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
