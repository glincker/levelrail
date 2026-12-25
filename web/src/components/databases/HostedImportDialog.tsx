import { useEffect, useId, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  hostedStatusKey,
  preflightHostedImport,
  runHostedImport,
  useHostedImportStatus,
  type HostedCheck,
  type HostedPreflight,
} from '../../queries/hostedImport'

export function HostedImportDialog({
  database,
  onClose,
}: {
  database: string
  onClose: () => void
}) {
  const { t } = useTranslation('hostedImport')
  const id = useId()
  const qc = useQueryClient()
  const status = useHostedImportStatus(database)
  // The URL holds a password: component state only, dropped on unmount.
  const [url, setUrl] = useState('')
  const [frozen, setFrozen] = useState(false)
  const [allowLarge, setAllowLarge] = useState(false)
  const [createRoles, setCreateRoles] = useState(false)
  const [result, setResult] = useState<HostedPreflight | null>(null)
  const [busy, setBusy] = useState<'check' | 'run' | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [started, setStarted] = useState(false)
  const abort = useRef<AbortController | null>(null)
  useEffect(() => () => abort.current?.abort(), [])

  const copying = status.data?.status === 'copying'
  const body = {
    url: url.trim(),
    writes_frozen: frozen,
    allow_large: allowLarge,
    create_missing_roles: createRoles,
  }
  const canCheck = body.url !== '' && busy === null && !copying
  const canRun = canCheck && frozen && result !== null && !result.blocked
  const needsLarge = result?.checks.some(
    (c) => c.id === 'size_limit' && c.severity !== 'ok',
  )
  const needsRoles = (result?.probe.policy_roles?.length ?? 0) > 0

  // A finding only holds for the inputs it was computed from.
  function edit<T>(set: (value: T) => void, value: T) {
    set(value)
    setResult(null)
    setError(null)
  }

  async function check() {
    if (!canCheck) return
    setBusy('check')
    setError(null)
    setResult(null)
    abort.current = new AbortController()
    try {
      setResult(
        await preflightHostedImport(database, body, abort.current.signal),
      )
    } catch (err) {
      setError(err instanceof Error ? err.message : t('failed'))
    } finally {
      setBusy(null)
    }
  }

  async function run() {
    if (!canRun) return
    setBusy('run')
    setError(null)
    try {
      const info = await runHostedImport(database, body)
      qc.setQueryData(hostedStatusKey(database), info)
      setUrl('')
      setResult(null)
      setStarted(true)
    } catch (err) {
      setError(err instanceof Error ? err.message : t('failed'))
    } finally {
      setBusy(null)
    }
  }

  return (
    <ModalShell
      open
      size="md"
      keepOpenOnOutsidePress
      focusBody
      title={t('title')}
      subtitle={t('subtitle', { name: database })}
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
    >
      <form
        className="space-y-3"
        autoComplete="off"
        onSubmit={(e) => {
          e.preventDefault()
          if (canRun) void run()
          else void check()
        }}
      >
        <div className="space-y-1">
          <Label htmlFor={`${id}-url`}>{t('url.label')}</Label>
          <Input
            id={`${id}-url`}
            type="password"
            autoComplete="new-password"
            spellCheck={false}
            value={url}
            disabled={busy !== null || copying}
            aria-describedby={`${id}-url-hint`}
            onChange={(e) => edit(setUrl, e.target.value)}
          />
          <p id={`${id}-url-hint`} className="text-xs text-muted-foreground">
            {t('url.hint')}
          </p>
        </div>
        <Option
          id={`${id}-frozen`}
          label={t('frozen')}
          checked={frozen}
          disabled={busy !== null || copying}
          onChange={(v) => edit(setFrozen, v)}
        />
        {needsLarge || allowLarge ? (
          <Option
            id={`${id}-large`}
            label={t('allowLarge')}
            checked={allowLarge}
            disabled={busy !== null}
            onChange={(v) => edit(setAllowLarge, v)}
          />
        ) : null}
        {needsRoles || createRoles ? (
          <Option
            id={`${id}-roles`}
            label={t('createRoles')}
            checked={createRoles}
            disabled={busy !== null}
            onChange={(v) => edit(setCreateRoles, v)}
          />
        ) : null}
        {result ? <Findings result={result} /> : null}
        {result && !result.blocked ? (
          <Alert variant="warning">
            <AlertDescription>
              {t('replaces', { name: database })}
            </AlertDescription>
          </Alert>
        ) : null}
        {error ? (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        ) : null}
        <p role="status" className="text-sm text-muted-foreground">
          {copying
            ? t('status.copying')
            : status.data?.status === 'verified'
              ? t('status.verified', { tables: status.data.checked })
              : status.data?.status === 'failed'
                ? t('status.failed', {
                    reason:
                      status.data.failure?.summary ?? status.data.reason ?? '',
                  })
                : null}
        </p>
        <ModalFooter>
          <Button type="button" variant="ghost" onClick={onClose}>
            {started ? t('close') : t('cancel')}
          </Button>
          <Button
            type="button"
            variant="outline"
            disabled={!canCheck}
            onClick={() => void check()}
          >
            {busy === 'check' ? t('checking') : t('check')}
          </Button>
          <Button type="submit" disabled={!canRun}>
            {busy === 'run' ? t('starting') : t('run')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

function Option({
  id,
  label,
  checked,
  disabled,
  onChange,
}: {
  id: string
  label: string
  checked: boolean
  disabled: boolean
  onChange: (checked: boolean) => void
}) {
  return (
    <div className="flex items-start gap-2">
      <Checkbox
        id={id}
        className="mt-0.5"
        checked={checked}
        disabled={disabled}
        onCheckedChange={(next) => onChange(next === true)}
      />
      <Label htmlFor={id} className="font-normal">
        {label}
      </Label>
    </div>
  )
}

const TONE: Record<HostedCheck['severity'], string> = {
  ok: 'text-muted-foreground',
  warn: 'text-warning',
  block: 'text-destructive',
}

function Findings({ result }: { result: HostedPreflight }) {
  const { t } = useTranslation('hostedImport')
  return (
    <section aria-label={t('findings')} className="space-y-1">
      <p className="text-sm font-medium break-all">
        {t(result.blocked ? 'blocked' : 'ready', { source: result.source })}
      </p>
      <ul className="space-y-1 text-sm">
        {result.checks.map((c) => (
          <li key={c.id} className={TONE[c.severity]}>
            <span className="font-medium">{t(`severity.${c.severity}`)}: </span>
            {c.message}
            {c.next_action ? ` ${c.next_action}` : null}
          </li>
        ))}
      </ul>
    </section>
  )
}
