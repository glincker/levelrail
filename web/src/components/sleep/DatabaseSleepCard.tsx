import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { MoonGlassIcon, PlayGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { RoleGate } from '@/components/ui/RoleGate'
import { toast } from '@/components/ui/toast'
import { RelativeTime, StatusPill } from '@/components/kit'
import {
  useDatabaseSleep,
  useDatabaseSleepActions,
  type DatabaseSleepBlocker,
} from '../../queries/databaseSleep'

// Mirrors the blocker codes in internal/dbsleep/eligibility.go.
const BLOCKER_KEYS = {
  database_stopped: 'sleep.blocker.database_stopped',
  linked_apps_running: 'sleep.blocker.linked_apps_running',
  linked_apps_unverified: 'sleep.blocker.linked_apps_unverified',
  pooler_enabled: 'sleep.blocker.pooler_enabled',
  dependent_database_busy: 'sleep.blocker.dependent_database_busy',
  protected_environment: 'sleep.blocker.protected_environment',
  restore_running: 'sleep.blocker.restore_running',
  import_or_restore_running: 'sleep.blocker.import_or_restore_running',
  upgrade_running: 'sleep.blocker.upgrade_running',
  backup_running: 'sleep.blocker.backup_running',
} as const

export function Blocker({ blocker }: { blocker: DatabaseSleepBlocker }) {
  const { t } = useTranslation('databases')
  const key = BLOCKER_KEYS[blocker.code as keyof typeof BLOCKER_KEYS]
  return (
    <li className="space-y-0.5">
      {key ? <p className="text-sm text-foreground">{t(key)}</p> : null}
      {/* The server detail names the apps or environment, and counts hidden apps. */}
      <p className="text-xs break-words text-muted-foreground">
        {blocker.detail}
      </p>
    </li>
  )
}

/** DatabaseSleepCard shows whether a database sleeps, what blocks it, and the two actions. */
export function DatabaseSleepCard({ name }: { name: string }) {
  const { t } = useTranslation('databases')
  const { data, error } = useDatabaseSleep(name)
  const { sleep, wake } = useDatabaseSleepActions(name)
  const [confirming, setConfirming] = useState(false)

  if (!data) {
    return error ? (
      <p role="alert" className="text-sm text-muted-foreground">
        {t('sleep.loadError', { message: error.message })}
      </p>
    ) : null
  }

  function runWake() {
    wake.mutate(undefined, {
      onSuccess: () => {
        toast.add({ title: t('sleep.wakeToast', { name }), type: 'success' })
      },
      onError: (err) => {
        toast.add({ title: err.message, type: 'error' })
      },
    })
  }

  function runSleep() {
    sleep.mutate(undefined, {
      onSuccess: () => {
        setConfirming(false)
        toast.add({ title: t('sleep.sleepToast', { name }), type: 'success' })
      },
    })
  }

  const state = data.sleeping ? 'asleep' : data.stopped ? 'stopped' : 'awake'

  return (
    <Card>
      <CardContent className="space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <MoonGlassIcon className="size-5" aria-hidden="true" />
            <h2 className="text-sm font-semibold text-foreground">
              {t('sleep.title')}
            </h2>
            <StatusPill
              tone={state === 'awake' ? 'success' : 'neutral'}
              label={t(`sleep.state.${state}`)}
            />
            {data.sleeping && data.since ? (
              <span className="text-xs text-muted-foreground">
                {t('sleep.since')} <RelativeTime at={data.since} />
              </span>
            ) : null}
          </div>
          {data.sleeping ? (
            <RoleGate ability="deploy">
              <Button size="sm" disabled={wake.isPending} onClick={runWake}>
                <PlayGlassIcon size="1.4em" aria-hidden="true" />
                {wake.isPending ? t('sleep.waking') : t('sleep.wake')}
              </Button>
            </RoleGate>
          ) : (
            <RoleGate ability="write:sensitive">
              <Button
                size="sm"
                variant="outline"
                disabled={!data.eligible || sleep.isPending}
                onClick={() => {
                  sleep.reset()
                  setConfirming(true)
                }}
              >
                {t('sleep.sleep')}
              </Button>
            </RoleGate>
          )}
        </div>
        <p className="text-sm text-muted-foreground">
          {t(`sleep.hint.${state}`)}
        </p>
        {!data.sleeping && data.blockers.length > 0 ? (
          <div className="space-y-2">
            <h3 className="text-xs font-medium text-muted-foreground uppercase">
              {t('sleep.blockedTitle')}
            </h3>
            <ul className="space-y-2 border-l-2 border-border pl-3">
              {data.blockers.map((b) => (
                <Blocker key={b.code} blocker={b} />
              ))}
            </ul>
          </div>
        ) : null}
      </CardContent>
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('sleep.confirmTitle', { name })}
        consequences={[t('sleep.confirmRefused'), t('sleep.confirmKept')]}
        confirmLabel={t('sleep.sleep')}
        pendingLabel={t('sleep.sleepPending')}
        focusCancel
        pending={sleep.isPending}
        error={sleep.error?.message}
        onConfirm={runSleep}
      />
    </Card>
  )
}

// ref: 97ac47edd941
