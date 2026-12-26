import { Suspense, lazy, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Field, FieldHint, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { Skeleton } from '@/components/ui/skeleton'
import { LoadError } from '../LoadError'
import { formatBytes, formatDate } from '../../lib/format'
import { appVolumePrefix, mountableVolumeName } from '../../lib/volumeSwitch'
import { useNodeListOptional } from '../../queries/nodes'
import { useRestoreVolumeTo } from '../../queries/backupProtection'
import { useVolumeBackupHistory } from '../../queries/volumeBackupHistory'

const VolumeSwitchPanel = lazy(() =>
  import('./VolumeSwitchPanel').then((m) => ({ default: m.VolumeSwitchPanel })),
)

const SAME_NODE = '__same__'
type Destination = 'same' | 'other'

/** RestoreWizardDialog restores a volume backup into a new volume, never over an existing one. */
export function RestoreWizardDialog({
  app,
  volume,
  open,
  onOpenChange,
}: {
  app: string
  volume: string
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation('backups')
  const history = useVolumeBackupHistory(app, volume)
  const nodes = useNodeListOptional()
  const restore = useRestoreVolumeTo(app, volume)

  const [step, setStep] = useState(0)
  const [backupId, setBackupId] = useState('')
  const [destination, setDestination] = useState<Destination>('same')
  const [targetApp, setTargetApp] = useState('')
  const [nodeId, setNodeId] = useState(SAME_NODE)
  // The server's own default name cannot be mounted by the app, so propose one that can.
  const [newName, setNewName] = useState(() => mountableVolumeName(app, volume))
  const [restoredName, setRestoredName] = useState('')
  const [restoreId, setRestoreId] = useState('')

  const succeeded = (history.data ?? []).filter((b) => b.status === 'succeeded')
  const chosen = backupId || succeeded[0]?.id || ''
  const nodeList = nodes.data ?? []
  const nodeLabel =
    nodeId === SAME_NODE
      ? t('restoreWizard.sameNode')
      : (nodeList.find((n) => n.id === nodeId)?.name ?? nodeId)
  const trimmedApp = targetApp.trim()
  const destinationValid = destination === 'same' || trimmedApp.length > 0

  function close(next: boolean) {
    onOpenChange(next)
    if (!next) {
      setStep(0)
      setBackupId('')
      setDestination('same')
      setTargetApp('')
      setNodeId(SAME_NODE)
      setNewName(mountableVolumeName(app, volume))
      setRestoredName('')
      setRestoreId('')
      restore.reset()
    }
  }

  function start() {
    restore.mutate(
      {
        backup_id: chosen,
        // Another app's volume is named by the server, after that app.
        new_volume_name:
          destination === 'same' ? newName.trim() || undefined : undefined,
        target_app: destination === 'other' ? trimmedApp : undefined,
        node_id: nodeId === SAME_NODE ? undefined : nodeId,
      },
      {
        onSuccess: (res) => {
          toast.add({
            title: t('restoreWizard.started', { name: res.new_volume_name }),
            description: t('restoreWizard.startedDescription'),
            type: 'success',
          })
          setRestoredName(res.new_volume_name)
          setRestoreId(res.id)
          setStep(3)
        },
        onError: (err) => {
          toast.add({
            title: t('restoreWizard.failed'),
            description: err.message,
            type: 'error',
          })
        },
      },
    )
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={close}
      size="sm"
      title={t('restoreWizard.title', { app, volume })}
      subtitle={t('restoreWizard.description')}
      focusBody
    >
      <div className="grid gap-4">
        {step === 0 ? (
          history.isLoading ? (
            <Skeleton className="h-9 w-full" />
          ) : history.isError ? (
            <LoadError
              error={history.error}
              onRetry={() => void history.refetch()}
            />
          ) : succeeded.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              {t('restoreWizard.noBackups')}
            </p>
          ) : (
            <Field>
              <FieldLabel htmlFor="restore-backup">
                {t('restoreWizard.backup')}
              </FieldLabel>
              <Select
                value={chosen || null}
                onValueChange={(v) => {
                  setBackupId(v ?? '')
                }}
              >
                <SelectTrigger id="restore-backup" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {succeeded.map((b) => (
                    <SelectItem key={b.id} value={b.id}>
                      {formatDate(b.started_at, '-')} (
                      {formatBytes(b.size_bytes)})
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
          )
        ) : null}

        {step === 1 ? (
          <div className="space-y-4">
            <Field>
              <FieldLabel htmlFor="restore-destination">
                {t('restoreWizard.destination')}
              </FieldLabel>
              <Select
                value={destination}
                onValueChange={(v) => {
                  setDestination(v === 'other' ? 'other' : 'same')
                }}
              >
                <SelectTrigger id="restore-destination" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="same">
                    {t('restoreWizard.sameApp')}
                  </SelectItem>
                  <SelectItem value="other">
                    {t('restoreWizard.otherApp')}
                  </SelectItem>
                </SelectContent>
              </Select>
            </Field>
            {destination === 'other' ? (
              <Field>
                <FieldLabel htmlFor="restore-target-app">
                  {t('restoreWizard.targetApp')}
                </FieldLabel>
                <Input
                  id="restore-target-app"
                  autoComplete="off"
                  spellCheck={false}
                  value={targetApp}
                  onChange={(e) => {
                    setTargetApp(e.target.value)
                  }}
                />
                <FieldHint>{t('restoreWizard.targetAppHint')}</FieldHint>
              </Field>
            ) : null}
            {nodes.isError ? (
              <LoadError
                error={nodes.error}
                onRetry={() => void nodes.refetch()}
              />
            ) : null}
            <Field>
              <FieldLabel htmlFor="restore-node">
                {t('restoreWizard.node')}
              </FieldLabel>
              <Select
                value={nodeId}
                onValueChange={(v) => {
                  setNodeId(v ?? SAME_NODE)
                }}
              >
                <SelectTrigger id="restore-node" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={SAME_NODE}>
                    {t('restoreWizard.sameNode')}
                  </SelectItem>
                  {nodeList.map((n) => (
                    <SelectItem key={n.id} value={n.id}>
                      {n.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            {destination === 'same' ? (
              <Field>
                <FieldLabel htmlFor="restore-new-name">
                  {t('restoreWizard.newName')}
                </FieldLabel>
                <Input
                  id="restore-new-name"
                  autoComplete="off"
                  spellCheck={false}
                  value={newName}
                  onChange={(e) => {
                    setNewName(e.target.value)
                  }}
                />
                <FieldHint>
                  {t('restoreWizard.newNameHint', {
                    prefix: appVolumePrefix(app),
                  })}
                </FieldHint>
              </Field>
            ) : null}
          </div>
        ) : null}

        {step === 2 ? (
          <p className="text-sm text-foreground">
            {t('restoreWizard.summary', {
              backup: chosen,
              name:
                destination === 'other'
                  ? `app-${trimmedApp}-${volume}`
                  : newName.trim() || t('restoreWizard.generatedName'),
              node: nodeLabel,
            })}
          </p>
        ) : null}

        {step === 3 && destination === 'same' ? (
          <Suspense fallback={null}>
            <VolumeSwitchPanel
              app={app}
              volume={volume}
              restored={restoredName}
              restoreId={restoreId}
              onClose={() => {
                close(false)
              }}
            />
          </Suspense>
        ) : null}

        {step === 3 && destination === 'other' ? (
          <div className="space-y-3 text-sm">
            <p className="font-medium text-foreground">
              {t('restoreWizard.checkTitle')}
            </p>
            <ol className="list-decimal space-y-1 pl-5 text-muted-foreground">
              <li>{t('restoreWizard.checkOpen')}</li>
              <li>{t('restoreWizard.checkData', { name: restoredName })}</li>
              <li>{t('restoreWizard.checkSwitch', { name: restoredName })}</li>
            </ol>
            <Link
              to="/apps/$name"
              params={{ name: trimmedApp }}
              className="text-primary underline underline-offset-2"
              onClick={() => {
                close(false)
              }}
            >
              {t('restoreWizard.checkLink')}
            </Link>
          </div>
        ) : null}

        {step === 3 && destination === 'same' ? null : (
          <ModalFooter>
            {step === 3 ? (
              <Button
                type="button"
                onClick={() => {
                  close(false)
                }}
              >
                {t('restoreWizard.done')}
              </Button>
            ) : null}
            {step === 3 ? null : (
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  if (step === 0) close(false)
                  else setStep(step - 1)
                }}
              >
                {step === 0
                  ? t('restoreWizard.cancel')
                  : t('restoreWizard.back')}
              </Button>
            )}
            {step === 3 ? null : step < 2 ? (
              <Button
                type="button"
                disabled={
                  (step === 0 && !chosen) || (step === 1 && !destinationValid)
                }
                onClick={() => {
                  setStep(step + 1)
                }}
              >
                {t('restoreWizard.next')}
              </Button>
            ) : (
              <Button
                type="button"
                disabled={restore.isPending}
                onClick={start}
              >
                {t('restoreWizard.start')}
              </Button>
            )}
          </ModalFooter>
        )}
      </div>
    </ModalShell>
  )
}
