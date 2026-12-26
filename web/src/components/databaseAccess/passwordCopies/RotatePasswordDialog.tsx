import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ModalShell } from '@/components/ui/modal-shell'
import { useRestartApp } from '../../../queries/apps'
import { useStepUpGate } from '../../../hooks/useStepUpGate'
import { EnvApiError } from '../../../queries/envProtection'
import {
  PASSWORD_COPIES_CHANGED,
  databasePasswordRotationKeys,
  findPasswordCopies,
  previewDatabasePasswordRotation,
  stepUpScopeFor,
  useDatabasePasswordRotation,
  useRotateDatabasePassword,
  type DatabasePasswordRotation,
  type PasswordCopies,
} from '../../../queries/databasePasswordRotation'
import { StepUpDialog } from '../../env/StepUpDialog'
import { PasswordCopyRows } from './PasswordCopyRows'
import { copyChoice } from './copyChoice'

function RestartMissed({ apps }: Readonly<{ apps: string[] }>) {
  const { t } = useTranslation('passwordCopies')
  const restart = useRestartApp()
  const [busy, setBusy] = useState(false)
  // Empty text means the app restarted, anything else is why it did not.
  const [outcome, setOutcome] = useState<Record<string, string>>({})
  const left = apps.filter((app) => outcome[app] !== '')

  const run = async () => {
    setBusy(true)
    for (const app of left) {
      let failure = ''
      try {
        await restart.mutateAsync(app)
      } catch (e) {
        failure = e instanceof Error ? e.message : t('failed')
      }
      setOutcome((prev) => ({ ...prev, [app]: failure }))
    }
    setBusy(false)
  }

  return (
    <div className="space-y-2">
      <ul aria-live="polite">
        {apps
          .filter((app) => app in outcome)
          .map((app) => (
            <li key={app}>
              {outcome[app] === ''
                ? t('restart.done', { app })
                : t('restart.failed', { app, error: outcome[app] })}
            </li>
          ))}
      </ul>
      {left.length > 0 ? (
        <Button
          writeAction
          variant="outline"
          size="sm"
          disabled={busy}
          onClick={() => {
            void run()
          }}
        >
          {busy ? t('restart.pending') : t('restart.action')}
        </Button>
      ) : null}
    </div>
  )
}

function RotationResult({
  databaseName,
  result,
}: Readonly<{ databaseName: string; result: DatabasePasswordRotation }>) {
  const { t } = useTranslation('passwordCopies')
  const { data: live } = useDatabasePasswordRotation(databaseName, true)
  const mine = result.restarted_apps ?? []
  // Apps of this rotation only: another restart of the same database is not its business.
  const waiting = ((live ?? result).restarting_apps ?? []).filter((app) =>
    mine.includes(app),
  )
  const missed = result.not_restarted_apps ?? []
  return (
    <div className="space-y-3">
      <p role="status">
        {waiting.length > 0
          ? t('result.waiting', { apps: waiting.join(', ') })
          : t('result.done', { count: mine.length })}
      </p>
      {missed.length > 0 ? (
        <Alert variant="destructive">
          <AlertDescription>
            {t('result.missed', { apps: missed.join(', ') })}
          </AlertDescription>
        </Alert>
      ) : null}
      {missed.length > 0 ? <RestartMissed apps={missed} /> : null}
    </div>
  )
}

/** Shows which apps restart and which hold a copy of the password, links those copies and rotates. */
export default function RotatePasswordDialog({
  databaseName,
  engine,
  onClose,
}: Readonly<{ databaseName: string; engine?: string; onClose: () => void }>) {
  const { t } = useTranslation('passwordCopies')
  const { t: tAccess } = useTranslation('databaseAccess')
  const rotate = useRotateDatabasePassword(databaseName)
  const [plan, setPlan] = useState<PasswordCopies>()
  const [unlinked, setUnlinked] = useState<ReadonlySet<string>>(new Set())
  const [accepted, setAccepted] = useState(false)
  const [error, setError] = useState<string>()
  const [result, setResult] = useState<DatabasePasswordRotation>()

  const preview = useQuery({
    queryKey: [
      ...databasePasswordRotationKeys.detail(databaseName),
      'preview',
    ] as const,
    queryFn: () => previewDatabasePasswordRotation(databaseName),
    gcTime: 0,
  })

  const onError = useCallback(
    (e: unknown) => {
      setError(e instanceof Error ? e.message : t('failed'))
      // The old list no longer says what would happen, so it must be read again.
      if (e instanceof EnvApiError && e.code === PASSWORD_COPIES_CHANGED) {
        setPlan(undefined)
        setAccepted(false)
      }
    },
    [t],
  )
  const { guard, pending, onVerified, cancel } = useStepUpGate(onError)

  const load = useCallback(
    () =>
      guard(stepUpScopeFor(databaseName), async () => {
        const found = await findPasswordCopies(databaseName)
        setPlan(found)
        setUnlinked(new Set())
        setAccepted(false)
        setError(undefined)
      }),
    [guard, databaseName],
  )
  useEffect(() => {
    void load()
  }, [load])

  const copies = plan?.copies ?? []
  const unchecked = plan?.unchecked ?? []
  const held = plan?.held_apps ?? []
  const choice = plan ? copyChoice(plan, unlinked) : undefined
  const left = choice?.keep.length ?? 0
  const links = choice?.link.length ?? 0
  const apps = preview.data?.apps ?? []
  const suspended = preview.data?.suspended_apps ?? []
  const ready =
    plan !== undefined &&
    !plan.restricted &&
    held.length === 0 &&
    preview.data !== undefined &&
    (left === 0 || accepted)

  const confirm = () => {
    setError(undefined)
    void guard(stepUpScopeFor(databaseName), async () => {
      setResult(await rotate.mutateAsync(choice))
    })
  }

  return (
    <>
      <ModalShell
        open={!pending}
        onOpenChange={(open) => {
          if (!open && !rotate.isPending) onClose()
        }}
        keepOpenOnOutsidePress
        size="md"
        title={tAccess('rotation.confirmTitle')}
        subtitle={tAccess('rotation.confirmDescription')}
        footer={
          result ? (
            <Button onClick={onClose}>{t('close')}</Button>
          ) : (
            <>
              <Button
                variant="outline"
                onClick={onClose}
                disabled={rotate.isPending}
              >
                {t('cancel')}
              </Button>
              {plan ? (
                <Button
                  writeAction
                  onClick={confirm}
                  disabled={!ready || rotate.isPending}
                >
                  {rotate.isPending
                    ? tAccess('rotation.confirmPending')
                    : links > 0
                      ? t('linkAndRotate', { count: links })
                      : tAccess('rotation.confirmAction')}
                </Button>
              ) : (
                <Button
                  onClick={() => {
                    void load()
                  }}
                >
                  {t('checkAgain')}
                </Button>
              )}
            </>
          )
        }
      >
        {result ? (
          <RotationResult databaseName={databaseName} result={result} />
        ) : (
          <div className="space-y-4 text-sm">
            <ul className="list-disc space-y-1 pl-5">
              <li>
                {preview.isLoading
                  ? tAccess('rotation.loading')
                  : apps.length > 0
                    ? tAccess('rotation.willRestart', {
                        count: apps.length,
                        apps: apps.join(', '),
                      })
                    : tAccess('rotation.noRestart')}
              </li>
              <li>{tAccess('rotation.verifies')}</li>
              {/* DocumentDB's container is replaced so its probes carry the new password. */}
              {engine === 'documentdb' ? (
                <li>{tAccess('rotation.interruption')}</li>
              ) : null}
              {suspended.length > 0 ? (
                <li>
                  {tAccess('rotation.suspended', {
                    apps: suspended.join(', '),
                  })}
                </li>
              ) : null}
            </ul>
            {plan?.restricted ? (
              <Alert variant="destructive">
                <AlertDescription>{t('restricted')}</AlertDescription>
              </Alert>
            ) : null}
            {held.length > 0 ? (
              <Alert variant="destructive">
                <AlertDescription>
                  {t('held', { apps: held.join(', ') })}
                </AlertDescription>
              </Alert>
            ) : null}
            {copies.length > 0 ? (
              <section className="space-y-1">
                <h3 className="font-medium">
                  {t('found', { count: copies.length })}
                </h3>
                <p className="text-xs text-muted-foreground">{t('explain')}</p>
                <PasswordCopyRows
                  copies={copies}
                  unlinked={unlinked}
                  onToggle={(id, link) => {
                    setAccepted(false)
                    setUnlinked((prev) => {
                      const next = new Set(prev)
                      if (link) next.delete(id)
                      else next.add(id)
                      return next
                    })
                  }}
                />
              </section>
            ) : plan && !plan.restricted ? (
              <p>{t('none')}</p>
            ) : null}
            {left > 0 && !plan?.restricted ? (
              <label className="flex items-start gap-2">
                <Checkbox
                  checked={accepted}
                  onCheckedChange={(checked) => {
                    setAccepted(checked)
                  }}
                  className="mt-0.5"
                  aria-label={t('accept', { count: left })}
                />
                <span>{t('accept', { count: left })}</span>
              </label>
            ) : null}
            {unchecked.length > 0 ? (
              <p className="text-xs text-muted-foreground">
                {t('unchecked', {
                  names: unchecked
                    .map((c) => (c.key ? `${c.app} (${c.key})` : c.app))
                    .join(', '),
                })}
              </p>
            ) : null}
            {plan ? (
              <p className="text-xs text-muted-foreground">{t('elsewhere')}</p>
            ) : null}
            {preview.error ? (
              <p role="alert" className="text-destructive">
                {tAccess('rotation.previewFailed')}
              </p>
            ) : null}
            {error ? (
              <p role="alert" className="text-destructive">
                {error}
              </p>
            ) : null}
          </div>
        )}
      </ModalShell>
      <StepUpDialog
        scope={pending?.scope ?? null}
        onVerified={() => {
          void onVerified()
        }}
        onCancel={() => {
          cancel()
          if (!plan) onClose()
        }}
      />
    </>
  )
}

// ref: 51ebdcb7882b
