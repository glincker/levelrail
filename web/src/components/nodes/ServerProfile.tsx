import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { useNodeListOptional } from '../../queries/nodes'
import { useNodeProfileCopy } from '../../queries/nodeProfile'

function ApplyDialog({
  nodeId,
  onClose,
}: Readonly<{ nodeId: string; onClose: () => void }>) {
  const { t } = useTranslation('serverProfile')
  const others = (useNodeListOptional().data ?? []).filter(
    (n) => n.id !== nodeId,
  )
  const [targets, setTargets] = useState<string[]>([])
  const copy = useNodeProfileCopy(nodeId)
  const result = copy.data
  const applied = result?.targets.some((x) => x.applied) ?? false
  const changes = result?.targets.some((x) => x.changes.some((c) => !c.skipped))

  const toggle = (id: string, on: boolean) => {
    copy.reset()
    setTargets((cur) => (on ? [...cur, id] : cur.filter((x) => x !== id)))
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => !open && !copy.isPending && onClose()}
      size="md"
      title={t('title')}
      subtitle={t('subtitle')}
    >
      <div className="space-y-3 text-sm">
        <ul className="space-y-1">
          {others.map((n) => (
            <li key={n.id}>
              <label className="flex items-center gap-2">
                <Checkbox
                  checked={targets.includes(n.id)}
                  onCheckedChange={(on) => toggle(n.id, on === true)}
                />
                {n.name}
              </label>
            </li>
          ))}
        </ul>
        {result?.targets.map((target) => (
          <div key={target.node_id} className="space-y-1">
            <p className="font-medium">
              {target.name}
              {target.applied ? ` · ${t('applied')}` : null}
            </p>
            {target.error ? (
              <p className="text-tone-danger">{target.error}</p>
            ) : null}
            {target.changes.length === 0 ? <p>{t('same')}</p> : null}
            <ul className="font-mono text-xs">
              {target.changes.map((c) => (
                <li
                  key={`${c.section}:${c.name}`}
                  className={c.skipped ? 'text-muted-foreground' : ''}
                >
                  {c.name}: {c.before || '-'} &rarr; {c.after || '-'}
                  {c.skipped ? ` (${t('skipped')})` : null}
                </li>
              ))}
            </ul>
          </div>
        ))}
        {copy.isError ? (
          <p role="alert" className="text-tone-danger">
            {copy.error.message}
          </p>
        ) : null}
      </div>
      <ModalFooter>
        <Button variant="outline" onClick={onClose} disabled={copy.isPending}>
          {t('close')}
        </Button>
        {changes && !applied ? (
          <Button
            disabled={copy.isPending}
            onClick={() =>
              copy.mutate({ targets, fingerprint: result?.fingerprint })
            }
          >
            {t('apply')}
          </Button>
        ) : (
          <Button
            disabled={targets.length === 0 || copy.isPending || applied}
            onClick={() => copy.mutate({ targets })}
          >
            {t('preview')}
          </Button>
        )}
      </ModalFooter>
    </ModalShell>
  )
}

// Apply this server's settings to other servers, after a preview.
export function ServerProfile({ nodeId }: Readonly<{ nodeId: string }>) {
  const { t } = useTranslation('serverProfile')
  const [open, setOpen] = useState(false)

  return (
    <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border p-4">
      <p className="text-sm">{t('title')}</p>
      <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
        {t('choose')}
      </Button>
      {open ? (
        <ApplyDialog nodeId={nodeId} onClose={() => setOpen(false)} />
      ) : null}
    </div>
  )
}

// ref: e0bcf6c89c41
