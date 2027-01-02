import { LoadError } from '@/components/LoadError'
import { isHiddenError } from '@/lib/attentionIncomplete'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { formatBytes } from '@/lib/format'
import { useHubStepUp } from '../../hooks/useHubStepUp'
import {
  useDiskPlan,
  useFormatDisk,
  useHostDisks,
} from '../../queries/hostDisks'

function FormatDialog({
  nodeId,
  disk,
  onClose,
}: Readonly<{ nodeId: string; disk: string; onClose: () => void }>) {
  const { t } = useTranslation('addDisk')
  const plan = useDiskPlan(nodeId, disk)
  const format = useFormatDisk(nodeId)
  const [typed, setTyped] = useState('')
  const [failed, setFailed] = useState('')
  const stepUp = useHubStepUp('host', (e) =>
    setFailed(e instanceof Error ? e.message : String(e)),
  )
  const error = plan.error?.message ?? failed

  return (
    <ModalShell
      open
      onOpenChange={(open) => !open && !format.isPending && onClose()}
      keepOpenOnOutsidePress
      size="md"
      title={t('dialog.title', { disk })}
      subtitle={t('dialog.warning')}
    >
      <div className="space-y-3">
        {plan.data ? (
          <pre className="whitespace-pre-wrap break-all rounded-md border border-border p-3 font-mono text-xs">
            {plan.data.commands.join('\n')}
          </pre>
        ) : null}
        {format.data ? (
          <p className="text-sm">
            {t('dialog.done', { path: format.data.mount_path })}
          </p>
        ) : (
          <label className="block space-y-1 text-sm">
            <span>{t('dialog.confirm', { disk })}</span>
            <Input value={typed} onChange={(e) => setTyped(e.target.value)} />
          </label>
        )}
        {error ? (
          <p role="alert" className="text-tone-danger text-sm">
            {error}
          </p>
        ) : null}
      </div>
      <ModalFooter>
        <Button variant="outline" onClick={onClose} disabled={format.isPending}>
          {t('dialog.close')}
        </Button>
        {format.data ? null : (
          <Button
            variant="destructive"
            disabled={!plan.data || typed !== disk || format.isPending}
            onClick={() => {
              const chosen = plan.data
              if (!chosen) return
              setFailed('')
              void stepUp.run(async () => {
                await format.mutateAsync(chosen)
              })
            }}
          >
            {t('dialog.apply')}
          </Button>
        )}
      </ModalFooter>
      {stepUp.dialog}
    </ModalShell>
  )
}

// Empty disks of one server that can be formatted and mounted; hidden when there are none.
export function AddDiskCard({ nodeId }: Readonly<{ nodeId: string }>) {
  const { t } = useTranslation('addDisk')
  const { data, error, refetch } = useHostDisks(nodeId)
  const [picked, setPicked] = useState<string | null>(null)
  if (error && !data && !isHiddenError(error)) {
    return (
      <section className="rounded-lg border border-border p-4">
        <LoadError
          title={t('title')}
          error={error}
          onRetry={() => void refetch()}
        />
      </section>
    )
  }
  const empty = data?.supported ? data.disks.filter((d) => d.empty) : []
  if (empty.length === 0 && picked === null) return null

  return (
    <section className="rounded-lg border border-border p-4">
      <h3 className="text-sm font-medium">{t('title')}</h3>
      <ul className="mt-3 divide-y divide-border">
        {empty.map((d) => (
          <li
            key={d.name}
            className="flex flex-wrap items-center justify-between gap-2 py-2"
          >
            <p className="text-sm">
              <span className="font-mono">{d.name}</span>{' '}
              <span className="text-muted-foreground">
                {formatBytes(d.size_bytes)} {d.model}
              </span>
            </p>
            <Button
              size="sm"
              variant="outline"
              onClick={() => setPicked(d.name)}
            >
              {t('add')}
            </Button>
          </li>
        ))}
      </ul>
      {picked ? (
        <FormatDialog
          nodeId={nodeId}
          disk={picked}
          onClose={() => setPicked(null)}
        />
      ) : null}
    </section>
  )
}

// ref: 48ea15236e3f
