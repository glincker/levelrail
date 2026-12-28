import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { useSystemVolumes } from '../queries/systemVolumes'
import {
  useCreateSnapshot,
  usePrune,
  usePrunePreview,
  useRollback,
  useRollbackPreview,
  useVolumeSnapshots,
} from '../queries/volumeSnapshots'

function RollbackDialog({
  volume,
  snapshot,
  onClose,
}: Readonly<{ volume: string; snapshot: string; onClose: () => void }>) {
  const { t } = useTranslation('volumeSnapshots')
  const preview = useRollbackPreview(volume, snapshot)
  const rollback = useRollback(volume)
  const [typed, setTyped] = useState('')
  const error = preview.error ?? rollback.error
  const busy = (preview.data?.used_by.length ?? 0) > 0

  return (
    <ModalShell
      open
      onOpenChange={(open) => !open && !rollback.isPending && onClose()}
      keepOpenOnOutsidePress
      size="sm"
      title={t('dialog.title')}
      subtitle={t('dialog.warning')}
    >
      <div className="space-y-3 text-sm">
        {busy ? (
          <p className="text-tone-danger">
            {t('dialog.inUse', { names: preview.data?.used_by.join(', ') })}
          </p>
        ) : null}
        {preview.data?.destroys.length ? (
          <p className="text-tone-danger">
            {t('dialog.destroys', { names: preview.data.destroys.join(', ') })}
          </p>
        ) : null}
        {rollback.isSuccess ? (
          <p>{t('dialog.done')}</p>
        ) : (
          <label className="block space-y-1">
            <span>{t('dialog.confirm', { volume })}</span>
            <Input value={typed} onChange={(e) => setTyped(e.target.value)} />
          </label>
        )}
        {error ? (
          <p role="alert" className="text-tone-danger">
            {error.message}
          </p>
        ) : null}
      </div>
      <ModalFooter>
        <Button variant="outline" onClick={onClose}>
          {t('dialog.close')}
        </Button>
        {rollback.isSuccess ? null : (
          <Button
            variant="destructive"
            disabled={
              !preview.data || busy || typed !== volume || rollback.isPending
            }
            onClick={() =>
              rollback.mutate({
                snapshot,
                destroys: preview.data?.destroys ?? [],
              })
            }
          >
            {t('rollback')}
          </Button>
        )}
      </ModalFooter>
    </ModalShell>
  )
}

function PruneDialog({
  volume,
  onClose,
}: Readonly<{ volume: string; onClose: () => void }>) {
  const { t } = useTranslation('volumeSnapshots')
  const [keep, setKeep] = useState('5')
  const [typed, setTyped] = useState('')
  const count = Math.max(0, Math.floor(Number(keep)) || 0)
  const preview = usePrunePreview(volume, count)
  const prune = usePrune(volume)
  const plan = preview.data
  const names = plan ? [...plan.snapshots, ...plan.replaced] : []
  const error = preview.error ?? prune.error

  return (
    <ModalShell
      open
      onOpenChange={(open) => !open && !prune.isPending && onClose()}
      keepOpenOnOutsidePress
      size="sm"
      title={t('prune.title')}
      subtitle={t('prune.warning')}
    >
      <div className="space-y-3 text-sm">
        <label className="block space-y-1">
          <span>{t('prune.keep')}</span>
          <Input
            type="number"
            min={1}
            value={keep}
            onChange={(e) => setKeep(e.target.value)}
          />
        </label>
        {plan && names.length === 0 ? <p>{t('prune.nothing')}</p> : null}
        <ul className="max-h-40 overflow-auto font-mono text-xs">
          {names.map((n) => (
            <li key={n} className="break-all">
              {n}
            </li>
          ))}
        </ul>
        {prune.isSuccess ? (
          <p>{t('prune.done')}</p>
        ) : (
          <label className="block space-y-1">
            <span>{t('dialog.confirm', { volume })}</span>
            <Input value={typed} onChange={(e) => setTyped(e.target.value)} />
          </label>
        )}
        {error ? (
          <p role="alert" className="text-tone-danger">
            {error.message}
          </p>
        ) : null}
      </div>
      <ModalFooter>
        <Button variant="outline" onClick={onClose}>
          {t('dialog.close')}
        </Button>
        {prune.isSuccess ? null : (
          <Button
            variant="destructive"
            disabled={
              !plan || !names.length || typed !== volume || prune.isPending
            }
            onClick={() => plan && prune.mutate({ keep: count, plan })}
          >
            {t('prune.apply')}
          </Button>
        )}
      </ModalFooter>
    </ModalShell>
  )
}

// Instant snapshots for volumes that live on their own ZFS dataset or Btrfs subvolume.
export function VolumeSnapshots() {
  const { t, i18n } = useTranslation('volumeSnapshots')
  const volumes = useSystemVolumes()
  const [volume, setVolume] = useState('')
  const [picked, setPicked] = useState<string | null>(null)
  const { data } = useVolumeSnapshots(volume)
  const create = useCreateSnapshot(volume)
  const [pruning, setPruning] = useState(false)
  if (!volumes.data?.length) return null
  const when = new Intl.DateTimeFormat(i18n.language, {
    dateStyle: 'medium',
    timeStyle: 'short',
  })

  return (
    <section className="space-y-3 rounded-lg border border-border p-4">
      <h3 className="text-sm font-medium">{t('title')}</h3>
      <div className="flex flex-wrap items-center gap-2">
        <Select value={volume} onValueChange={(v) => setVolume(v ?? '')}>
          <SelectTrigger aria-label={t('volume')}>
            <SelectValue placeholder={t('volume')} />
          </SelectTrigger>
          <SelectContent>
            {volumes.data.map((v) => (
              <SelectItem key={v.name} value={v.name}>
                {v.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        {data?.supported ? (
          <Button
            size="sm"
            variant="outline"
            disabled={create.isPending}
            onClick={() => create.mutate()}
          >
            {t('take')}
          </Button>
        ) : null}
        {data?.supported ? (
          <Button size="sm" variant="ghost" onClick={() => setPruning(true)}>
            {t('prune.open')}
          </Button>
        ) : null}
      </div>
      {data && !data.supported ? (
        <p className="text-xs text-muted-foreground">{data.reason}</p>
      ) : null}
      <ul className="divide-y divide-border">
        {data?.snapshots.map((s) => (
          <li
            key={s.name}
            className="flex items-center justify-between gap-2 py-2 text-sm"
          >
            <span>{when.format(new Date(s.at))}</span>
            <Button size="sm" variant="ghost" onClick={() => setPicked(s.name)}>
              {t('rollback')}
            </Button>
          </li>
        ))}
      </ul>
      {create.isError ? (
        <p role="alert" className="text-tone-danger text-xs">
          {create.error.message}
        </p>
      ) : null}
      {pruning ? (
        <PruneDialog volume={volume} onClose={() => setPruning(false)} />
      ) : null}
      {picked ? (
        <RollbackDialog
          volume={volume}
          snapshot={picked}
          onClose={() => setPicked(null)}
        />
      ) : null}
    </section>
  )
}

// ref: 68d061544629
