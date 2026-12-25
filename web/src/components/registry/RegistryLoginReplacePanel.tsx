import { useEffect, useId, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useBlocker } from '@tanstack/react-router'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import { Progress } from '@/components/ui/progress'
import { toast } from '@/components/ui/toast'
import { useRootAnswer } from '../../hooks/useIsRoot'
import {
  deleteLogin,
  loginHost,
  replaceLogin,
  scanLoginUses,
  type AppResult,
  type ReplaceOutcome,
  type Unchecked,
} from '../../lib/registryLoginReplace'
import { appKeys } from '../../queries/apps'
import {
  registryCredentialKeys,
  useRegistryCredentialsOptional,
} from '../../queries/registryCredentials'
import type { RegistryCredential } from '../../types/registryCredential'

// An ended session must still reach sign in, or a signed out user keeps seeing cached data.
const leavingForAnotherPage = ({ next }: { next: { pathname: string } }) =>
  next.pathname !== '/login'

function UncheckedList({ items }: { items: Unchecked[] }) {
  const { t } = useTranslation('registryCredentials')
  if (items.length === 0) return null
  return (
    <div role="alert" className="grid gap-1 text-sm text-destructive">
      <p className="font-medium">{t('replace.notChecked.title')}</p>
      <ul className="grid gap-1">
        {items.map((item) => (
          <li key={item.what} className="break-all">
            {t(`replace.notChecked.${item.what}`)}
            {item.message ? `: ${item.message}` : null}
          </li>
        ))}
      </ul>
    </div>
  )
}

function AppLine({ app, result }: { app: string; result?: AppResult }) {
  const { t } = useTranslation('registryCredentials')
  const bad = result?.state === 'failed' || result?.state === 'unclear'
  return (
    <li className="break-all">
      {app}
      {result ? (
        <span className={bad ? 'text-destructive' : 'text-muted-foreground'}>
          {': '}
          {result.unverified
            ? t('replace.state.movedUnchecked')
            : t(`replace.state.${result.state}`)}
          {result.message ? `. ${result.message}` : null}
        </span>
      ) : null}
    </li>
  )
}

export function RegistryLoginReplacePanel({
  credential,
  onClose,
}: {
  credential: RegistryCredential
  onClose: () => void
}) {
  const { t } = useTranslation('registryCredentials')
  const { t: tc } = useTranslation('common')
  const id = useId()
  const queryClient = useQueryClient()
  const [to, setTo] = useState('')
  const [busy, setBusy] = useState(false)
  const [results, setResults] = useState<AppResult[]>([])
  const [running, setRunning] = useState<string[]>([])
  const [outcome, setOutcome] = useState<ReplaceOutcome | null>(null)
  const [deleteProblem, setDeleteProblem] = useState<string | null>(null)
  const role = useRootAnswer()
  const alive = useRef(true)
  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
    }
  }, [])
  const seesAll = role.root === true
  const scanKey = ['registry-login-replace', credential.id, seesAll]
  const scan = useQuery({
    queryKey: scanKey,
    queryFn: () => scanLoginUses(credential, seesAll),
    enabled: role.root !== undefined || role.failed,
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
  })
  const logins = useRegistryCredentialsOptional()
  const host = loginHost(credential.registry_host)
  const targets = (logins.data ?? []).filter(
    (c) => c.id !== credential.id && loginHost(c.registry_host) === host,
  )
  const target = targets.find((c) => c.id === to)

  const blocker = useBlocker({
    shouldBlockFn: leavingForAnotherPage,
    disabled: !busy,
    enableBeforeUnload: () => busy,
    withResolver: true,
  })

  const apps = scan.data?.apps ?? []
  const unchecked = scan.data?.unchecked ?? []
  const byApp = new Map(results.map((r) => [r.app, r]))
  const rows = [...new Set([...running, ...apps])]
  const unused =
    scan.data !== undefined &&
    rows.length === 0 &&
    unchecked.length === 0 &&
    !scan.data.mirror &&
    !scan.data.hostMatch

  // Invalidating removes this row, so it is the last thing done.
  function finishDeleted(description?: string) {
    toast.add({
      title: tc('confirmAction.registryCredential.success', {
        name: credential.name,
      }),
      description,
      type: 'success',
    })
    onClose()
    void queryClient.invalidateQueries({
      queryKey: registryCredentialKeys.all,
    })
  }

  function report(title: string, description: string) {
    setDeleteProblem(description ? `${title} ${description}` : title)
    toast.add({ title, description, type: 'error' })
  }

  async function move() {
    if (!target) return
    setBusy(true)
    setOutcome(null)
    setDeleteProblem(null)
    setResults([])
    setRunning(apps)
    const result = await replaceLogin(
      credential,
      target,
      apps,
      setResults,
      seesAll,
      () => alive.current,
    )
    if (result.kind === 'stopped') return
    setBusy(false)
    setOutcome(result)
    if (result.kind === 'test_failed') return
    setResults(result.results)
    queryClient.setQueryData(scanKey, result.left)
    void queryClient.invalidateQueries({ queryKey: appKeys.all })
    const count = result.results.filter((r) => r.state === 'moved').length
    const summary = t('replace.movedCount', { count, to: target.name })
    if (result.credential.state === 'deleted') {
      finishDeleted(summary)
      return
    }
    void queryClient.invalidateQueries({
      queryKey: registryCredentialKeys.all,
    })
    const title =
      result.credential.state === 'unclear'
        ? t('replace.deleteUnclear', { name: credential.name })
        : t('replace.kept', { name: credential.name })
    const detail =
      result.credential.state === 'kept' ? '' : ` ${result.credential.message}`
    report(title, `${summary}${detail}`)
  }

  async function removeOnly() {
    setBusy(true)
    setDeleteProblem(null)
    const result = await deleteLogin(credential.id)
    setBusy(false)
    if (result.state === 'deleted') {
      finishDeleted()
      return
    }
    report(
      result.state === 'unclear'
        ? t('replace.deleteUnclear', { name: credential.name })
        : tc('confirmAction.registryCredential.error', {
            name: credential.name,
          }),
      result.message,
    )
  }

  function close() {
    if (!busy) onClose()
  }

  const summaryLine = unused
    ? tc('confirmAction.registryCredential.unused')
    : apps.length > 0 && running.length === 0
      ? tc('confirmAction.registryCredential.usedBy', {
          apps: apps.join(', '),
        })
      : tc('confirmAction.registryCredential.consequence0')

  return (
    <>
      <ModalShell
        open
        onOpenChange={(open) => {
          if (!open) close()
        }}
        keepOpenOnOutsidePress
        size="md"
        title={
          <span className="flex items-center gap-1.5 text-destructive">
            <TriangleAlertGlassIcon
              className="size-6 text-tone-warning"
              aria-hidden="true"
            />
            {tc('confirmAction.registryCredential.title', {
              name: credential.name,
            })}
          </span>
        }
        subtitle={tc('confirmAction.registryCredential.consequence1')}
        focusBody
      >
        <div className="grid gap-4">
          {scan.isPending ? (
            <p role="status" className="text-sm text-muted-foreground">
              {t('replace.checking')}
            </p>
          ) : (
            <p className="text-sm break-all">{summaryLine}</p>
          )}
          {running.length > 0 ? (
            <ul
              aria-live="polite"
              className="grid max-h-48 gap-1 overflow-y-auto text-sm"
            >
              {rows.map((app) => (
                <AppLine key={app} app={app} result={byApp.get(app)} />
              ))}
            </ul>
          ) : null}
          {scan.data?.mirror ? (
            <p role="alert" className="text-sm text-destructive">
              {t('replace.mirror')}
            </p>
          ) : null}
          <UncheckedList items={unchecked} />
          {scan.data ? (
            <p className="text-sm text-muted-foreground">
              {scan.data.hostMatch ? `${t('replace.hostMatch')} ` : null}
              {t('replace.notListed')}
              {apps.length > 0 ? ` ${t('replace.noRestart')}` : null}
            </p>
          ) : null}
          {apps.length > 0 ? (
            <Field>
              <FieldLabel htmlFor={`${id}-to`}>
                {t('replace.target')}
              </FieldLabel>
              <NativeSelect
                id={`${id}-to`}
                value={to}
                disabled={busy}
                onChange={(event) => {
                  setTo(event.target.value)
                  setOutcome(null)
                }}
              >
                <option value="">{t('replace.choose')}</option>
                {targets.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name}
                  </option>
                ))}
              </NativeSelect>
              <FieldDescription>
                {logins.isError
                  ? logins.error.message
                  : logins.data && targets.length === 0
                    ? t('replace.noTarget', { host: credential.registry_host })
                    : t('replace.testFirst')}
              </FieldDescription>
            </Field>
          ) : null}
          {outcome?.kind === 'test_failed' ? (
            <p role="alert" className="text-sm break-all text-destructive">
              {outcome.unclear
                ? t('replace.testUnclear')
                : t('replace.testFailed', { message: outcome.message })}
            </p>
          ) : null}
          {deleteProblem ? (
            <p role="alert" className="text-sm break-all text-destructive">
              {deleteProblem}
            </p>
          ) : null}
          {busy && running.length > 0 ? (
            <div className="grid gap-2">
              <Progress
                value={results.length}
                max={running.length}
                aria-label={t('replace.progress')}
                className="motion-reduce:[&_[data-slot=progress-indicator]]:transition-none"
              />
              <p role="status" className="text-sm text-muted-foreground">
                {t('replace.keepOpen')}
              </p>
            </div>
          ) : null}
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              disabled={busy}
              onClick={close}
            >
              {t('replace.cancel')}
            </Button>
            <Button
              type="button"
              variant="destructive"
              disabled={busy || scan.isPending}
              onClick={() => {
                void removeOnly()
              }}
            >
              {unused
                ? tc('confirmAction.registryCredential.confirm')
                : t('replace.deleteAnyway')}
            </Button>
            {apps.length > 0 ? (
              <Button
                type="button"
                disabled={busy || !target}
                onClick={() => {
                  void move()
                }}
              >
                {target
                  ? t('replace.moveTo', {
                      count: apps.length,
                      to: target.name,
                    })
                  : t('replace.move')}
              </Button>
            ) : null}
          </ModalFooter>
        </div>
      </ModalShell>
      <ConfirmDialog
        open={blocker.status === 'blocked'}
        onOpenChange={(open) => {
          if (!open && blocker.status === 'blocked') blocker.reset()
        }}
        title={t('replace.leaveTitle')}
        description={t('replace.leaveBody')}
        confirmLabel={t('replace.leave')}
        cancelLabel={t('replace.stay')}
        onConfirm={() => {
          alive.current = false
          if (blocker.status === 'blocked') blocker.proceed()
        }}
      />
    </>
  )
}

// ref: fd0e418c6c0f
