import { lazy, Suspense, useState, type ReactNode } from 'react'
import {
  CameraGlassIcon,
  FileTextGlassIcon,
  GitForkGlassIcon,
  PauseGlassIcon,
  PlayGlassIcon,
} from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import {
  isChangingState,
  useBoxPower,
  type InstaboxBox,
} from '../../queries/instabox'

const BoxLogsDialog = lazy(() => import('./BoxLogsDialog'))
const CopyBoxDialog = lazy(() => import('./CopyBoxDialog'))

type Action = 'pause' | 'resume' | 'logs' | 'fork' | 'snapshot'

const POWER: Partial<Record<string, 'pause' | 'resume'>> = {
  running: 'pause',
  paused: 'resume',
}

/** Power, logs, snapshot and fork, before the other actions. A box made elsewhere asks first. */
export function BoxActions({
  account,
  box,
  canWrite,
  busy,
  expiring,
  onForked,
  children,
}: {
  account: string
  box: InstaboxBox
  canWrite: boolean
  busy: boolean
  expiring: boolean
  onForked: (box: InstaboxBox) => void
  children: ReactNode
}) {
  const t = useUntypedNamespaceT('instabox')
  const power = useBoxPower(account, box.id)
  const [logs, setLogs] = useState(false)
  const [copying, setCopying] = useState<'fork' | 'snapshot' | null>(null)
  const [asking, setAsking] = useState<Action | null>(null)
  const action = POWER[box.state]
  const Icon = action === 'resume' ? PlayGlassIcon : PauseGlassIcon

  const perform = (next: Action) => {
    setAsking(null)
    if (next === 'logs') setLogs(true)
    else if (next === 'fork' || next === 'snapshot') setCopying(next)
    else power.mutate({ action: next, confirm: !box.managed })
  }
  const start = (next: Action) => {
    if (box.managed) perform(next)
    else setAsking(next)
  }

  return (
    <div className="flex flex-wrap gap-2">
      {action ? (
        <Button
          type="button"
          size="sm"
          variant={action === 'resume' ? 'default' : 'outline'}
          disabled={!canWrite || busy || power.isPending}
          onClick={() => {
            start(action)
          }}
        >
          <Icon aria-hidden="true" />
          {t(`power.${action}`)}
        </Button>
      ) : null}
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={!canWrite}
        onClick={() => {
          start('logs')
        }}
      >
        <FileTextGlassIcon aria-hidden="true" />
        {t('power.logs')}
      </Button>
      {(
        [
          ['snapshot', CameraGlassIcon],
          ['fork', GitForkGlassIcon],
        ] as const
      ).map(([copy, CopyIcon]) => (
        <Button
          key={copy}
          type="button"
          size="sm"
          variant="outline"
          disabled={!canWrite || isChangingState(box.state)}
          onClick={() => {
            start(copy)
          }}
        >
          <CopyIcon aria-hidden="true" />
          {t(`power.${copy}`)}
        </Button>
      ))}
      {children}
      {expiring ? (
        <div className="flex w-full flex-wrap items-center gap-2">
          <p className="text-sm text-muted-foreground">
            {t('snapshotPrompt.text')}
          </p>
          <Button
            type="button"
            size="sm"
            disabled={!canWrite || isChangingState(box.state)}
            onClick={() => {
              start('snapshot')
            }}
          >
            <CameraGlassIcon aria-hidden="true" />
            {t('snapshotPrompt.action')}
          </Button>
        </div>
      ) : null}
      {power.error ? (
        <p role="alert" className="w-full text-sm text-destructive">
          {power.error.message}
        </p>
      ) : null}
      <ConfirmDialog
        open={asking !== null}
        onOpenChange={(open) => {
          if (!open) setAsking(null)
        }}
        title={t('power.elsewhereTitle')}
        consequences={[
          t('delete.box', { name: box.name, state: box.state }),
          t('delete.unmanaged'),
        ]}
        confirmLabel={asking ? t(`power.${asking}`) : ''}
        onConfirm={() => {
          if (asking) perform(asking)
        }}
      />
      <Suspense fallback={null}>
        {logs ? (
          <BoxLogsDialog
            account={account}
            box={box}
            onClose={() => {
              setLogs(false)
            }}
          />
        ) : null}
        {copying ? (
          <CopyBoxDialog
            account={account}
            source={
              copying === 'fork'
                ? { mode: 'fork', box }
                : { mode: 'snapshot', box }
            }
            onMade={onForked}
            onClose={() => {
              setCopying(null)
            }}
          />
        ) : null}
      </Suspense>
    </div>
  )
}

// ref: 322101e949ae
