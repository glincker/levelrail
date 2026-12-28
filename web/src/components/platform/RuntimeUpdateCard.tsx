import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  useRuntimeUpdate,
  useStartRuntimeUpdate,
} from '../../queries/runtimeUpdate'

function UpdateDialog({
  nodeId,
  onClose,
}: Readonly<{ nodeId: string; onClose: () => void }>) {
  const { t } = useTranslation('runtimeUpdate')
  const preview = useRuntimeUpdate(nodeId, true)
  const start = useStartRuntimeUpdate(nodeId)
  const [typed, setTyped] = useState('')
  const data = preview.data
  const error = preview.error ?? start.error
  const ready = !!data?.fingerprint && !data.blocked && data.packages.length > 0

  return (
    <ModalShell
      open
      onOpenChange={(open) => !open && !start.isPending && onClose()}
      keepOpenOnOutsidePress
      size="md"
      title={t('title')}
      subtitle={t('subtitle')}
    >
      <div className="space-y-3 text-sm">
        {preview.isPending ? <p>{t('checking')}</p> : null}
        {data && !data.supported ? <p>{data.reason}</p> : null}
        <ul className="space-y-1">
          {data?.checks.map((c) => (
            <li
              key={c.name}
              className={c.status === 'ok' ? '' : 'text-tone-danger'}
            >
              {t(`status.${c.status}`)}: {c.message}
            </li>
          ))}
        </ul>
        {data?.supported && data.packages.length === 0 ? (
          <p>{t('current')}</p>
        ) : null}
        <ul className="font-mono text-xs">
          {data?.packages.map((p) => (
            <li key={p.name}>
              {p.name} {p.current_version} &rarr; {p.new_version}
            </li>
          ))}
        </ul>
        {start.isSuccess ? <p>{t('started')}</p> : null}
        {ready && !start.isSuccess ? (
          <label className="block space-y-1">
            <span>{t('confirm')}</span>
            <Input value={typed} onChange={(e) => setTyped(e.target.value)} />
          </label>
        ) : null}
        {error ? (
          <p role="alert" className="text-tone-danger">
            {error.message}
          </p>
        ) : null}
      </div>
      <ModalFooter status={start.isPending ? t('backingUp') : undefined}>
        <Button variant="outline" onClick={onClose} disabled={start.isPending}>
          {t('close')}
        </Button>
        {start.isSuccess ? null : (
          <Button
            disabled={!ready || typed !== 'docker' || start.isPending}
            onClick={() =>
              data?.fingerprint && start.mutate(data.fingerprint)
            }
          >
            {t('start')}
          </Button>
        )}
      </ModalFooter>
    </ModalShell>
  )
}

// Guided Docker Engine update for the control plane server.
export function RuntimeUpdateCard({ nodeId }: Readonly<{ nodeId: string }>) {
  const { t } = useTranslation('runtimeUpdate')
  const [open, setOpen] = useState(false)

  return (
    <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border p-4">
      <p className="text-sm">{t('title')}</p>
      <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
        {t('check')}
      </Button>
      {open ? (
        <UpdateDialog nodeId={nodeId} onClose={() => setOpen(false)} />
      ) : null}
    </div>
  )
}
