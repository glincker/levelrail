// id: dfa336b2c0e9

import { LoadError } from '@/components/LoadError'
import { copyText } from '@/lib/clipboard'
import { useEffect, useId, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  CopyGlassIcon,
  RefreshCwGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { IacCodeBadge } from '../iac/IacCodeBadge'
import { ApiError } from '../../lib/apiError'
import { formatRelativeTime } from '../../lib/relativeTime'
import {
  gitSourceOptionsQueryOptions,
  repoHost,
  stackSyncQueryOptions,
  useApplyHeldStackSync,
  usePutStackSync,
  useRefreshStackSync,
  useRotateStackSyncSecret,
  type StackSyncConfig,
  type StackSyncInfo,
  type StackSyncSecret,
  type StackSyncStatus,
} from '../../queries/stackSync'

const KNOWN_CODES = [
  'sync_repo_unreachable',
  'sync_path_invalid',
  'sync_limits_exceeded',
  'sync_plan_failed',
  'sync_secret_in_repo',
  'sync_disk_low',
  'sync_apply_failed',
] as const
type KnownCode = (typeof KNOWN_CODES)[number]

function isKnownCode(c: string): c is KnownCode {
  return (KNOWN_CODES as readonly string[]).includes(c)
}

const COPIED_MS = 1500
const EMPTY: StackSyncConfig = {
  repo_url: '',
  branch: 'main',
  path: '',
  credential_ref: '',
  interval_seconds: undefined,
  webhook_only: false,
  enabled: false,
  apply: false,
  prune: false,
  deploy: false,
}

function SwitchRow({
  label,
  hint,
  warn,
  checked,
  disabled,
  onChange,
}: Readonly<{
  label: string
  hint: string
  warn?: boolean
  checked: boolean
  disabled: boolean
  onChange: (next: boolean) => void
}>) {
  return (
    <div
      className={
        warn
          ? 'flex items-center justify-between gap-3 rounded-lg border border-destructive/40 bg-destructive/5 px-2 py-1.5'
          : 'flex items-center justify-between gap-3 px-2 py-1.5'
      }
    >
      <div className="min-w-0">
        <div className="text-sm font-medium">{label}</div>
        <div className="text-xs text-muted-foreground">{hint}</div>
      </div>
      <Switch
        checked={checked}
        disabled={disabled}
        aria-label={label}
        onCheckedChange={onChange}
      />
    </div>
  )
}

function Field({
  label,
  value,
  onChange,
  disabled,
  placeholder,
  type,
}: Readonly<{
  label: string
  value: string
  onChange: (v: string) => void
  disabled: boolean
  placeholder?: string
  type?: string
}>) {
  const id = useId()
  return (
    <div className="min-w-0 space-y-1">
      <Label htmlFor={id} className="text-xs">
        {label}
      </Label>
      <Input
        id={id}
        type={type}
        value={value}
        placeholder={placeholder}
        disabled={disabled}
        onChange={(e) => {
          onChange(e.target.value)
        }}
      />
    </div>
  )
}

// A select of the apps whose git connection is on the entered repo's host; free text stays under Advanced.
function CredentialField({
  repoUrl,
  value,
  onChange,
  disabled,
}: Readonly<{
  repoUrl: string
  value: string
  onChange: (v: string) => void
  disabled: boolean
}>) {
  const { t } = useTranslation('stackSync')
  const id = useId()
  const [advanced, setAdvanced] = useState(false)
  const sources = useQuery({
    ...gitSourceOptionsQueryOptions,
    enabled: !disabled,
  })
  const host = repoHost(repoUrl)
  const names = (Array.isArray(sources.data) ? sources.data : [])
    .filter((s) => host !== '' && repoHost(s.repo_url) === host)
    .map((s) => s.service_name)
  const current = value.replace(/^app:/, '')
  if (current !== '' && !names.includes(current)) names.push(current)
  const empty = host === '' ? 'enterRepo' : names.length === 0 ? 'none' : null

  return (
    <div className="min-w-0 space-y-1">
      <div className="flex items-center justify-between gap-2">
        <Label htmlFor={id} className="text-xs">
          {advanced ? t('form.credentialAdvanced') : t('form.credential')}
        </Label>
        <Button
          type="button"
          variant="link"
          size="xs"
          aria-pressed={advanced}
          onClick={() => {
            setAdvanced((a) => !a)
          }}
        >
          {t('form.advanced')}
        </Button>
      </div>
      {advanced ? (
        <Input
          id={id}
          value={value}
          placeholder={t('form.credentialPlaceholder')}
          disabled={disabled}
          onChange={(e) => {
            onChange(e.target.value)
          }}
        />
      ) : (
        <NativeSelect
          id={id}
          className="w-full"
          value={current === '' ? '' : current}
          disabled={disabled || (empty === 'enterRepo' && current === '')}
          onChange={(e) => {
            onChange(e.target.value === '' ? '' : `app:${e.target.value}`)
          }}
        >
          <option value="">
            {empty === 'enterRepo'
              ? t('form.credentialEnterRepo')
              : empty === 'none'
                ? t('form.credentialNone')
                : t('form.credentialNoneSelected')}
          </option>
          {names.map((n) => (
            <option key={n} value={n}>
              {n}
            </option>
          ))}
        </NativeSelect>
      )}
    </div>
  )
}

function StatusRow({
  info,
  onViewPlan,
}: Readonly<{ info: StackSyncInfo; onViewPlan?: (rev: number) => void }>) {
  const { t } = useTranslation('stackSync')
  const s: StackSyncStatus | undefined = info.status
  const enabled = info.config?.enabled === true
  const counts = s?.counts ?? {}
  const code = s?.code
  return (
    <div className="space-y-1.5">
      <div className="flex flex-wrap items-center gap-2 text-xs">
        <Badge variant={enabled ? 'success' : 'muted'}>
          {enabled ? t('status.enabled') : t('status.disabled')}
        </Badge>
        {s ? (
          <>
            {s.commit ? (
              <span className="font-mono">
                {t('status.commit', { sha: s.commit.slice(0, 7) })}
              </span>
            ) : null}
            {s.checked_at ? (
              <span className="text-muted-foreground">
                {t('status.checked', {
                  when: formatRelativeTime(s.checked_at),
                })}
              </span>
            ) : null}
            {s.applied_commit ? (
              <span className="font-mono text-muted-foreground">
                {t('status.applied', { sha: s.applied_commit.slice(0, 7) })}
              </span>
            ) : null}
            {s.pending ? (
              <>
                <Badge variant="warning">{t('status.pending')}</Badge>
                {(['create', 'update', 'delete'] as const).map((k) => (
                  <span key={k}>
                    {t(`status.${k}`, { count: counts[k] ?? 0 })}
                  </span>
                ))}
                {s.revision && onViewPlan ? (
                  <Button
                    variant="link"
                    size="xs"
                    onClick={() => {
                      onViewPlan(s.revision ?? 0)
                    }}
                  >
                    {t('status.viewPlan')}
                  </Button>
                ) : null}
              </>
            ) : code ? null : (
              <span className="text-muted-foreground">
                {t('status.inSync')}
              </span>
            )}
          </>
        ) : (
          <span className="text-muted-foreground">
            {t('status.neverSynced')}
          </span>
        )}
      </div>
      {code ? (
        <div className="flex flex-wrap items-center gap-2 text-xs">
          <IacCodeBadge code={code} />
          <span>
            {isKnownCode(code) ? t(`codes.${code}`) : t('codes.unknown')}
          </span>
          {s?.detail ? (
            <span className="font-mono break-all text-muted-foreground">
              {s.detail}
            </span>
          ) : null}
        </div>
      ) : s?.detail ? (
        <p className="font-mono text-xs break-all text-muted-foreground">
          {s.detail}
        </p>
      ) : null}
    </div>
  )
}

// Offered only for a plan only stack that holds a commit it has not applied or queued.
function ApplyHeld({
  name,
  status,
}: Readonly<{ name: string; status: StackSyncStatus }>) {
  const { t } = useTranslation('stackSync')
  const apply = useApplyHeldStackSync(name)
  const [confirming, setConfirming] = useState(false)
  const commit = status.commit ?? ''

  return (
    <div>
      <Button
        size="sm"
        onClick={() => {
          apply.reset()
          setConfirming(true)
        }}
      >
        {t('held.action')}
      </Button>
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('held.title', { sha: commit.slice(0, 7) })}
        description={t('held.body', {
          create: status.counts?.create ?? 0,
          update: status.counts?.update ?? 0,
        })}
        confirmLabel={t('held.action')}
        pendingLabel={t('held.applying')}
        pending={apply.isPending}
        error={apply.isError ? apply.error.message : null}
        onConfirm={() => {
          apply.mutate(
            { apply_commit: commit, plan_hash: status.plan_hash ?? '' },
            {
              onSuccess: (res) => {
                setConfirming(false)
                toast.add({
                  title: res.pending ? t('held.approval') : t('held.applied'),
                  type: 'success',
                })
              },
            },
          )
        }}
      />
    </div>
  )
}

function RefreshButton({
  name,
  disabled,
  cooldownSeconds,
}: Readonly<{
  name: string
  disabled: boolean
  cooldownSeconds?: number
}>) {
  const { t } = useTranslation('stackSync')
  const refresh = useRefreshStackSync(name)
  const [cooling, setCooling] = useState<string | null>(null)

  useEffect(() => {
    // Without a server value the button stays enabled and the 429 message is the only guard.
    if (cooling === null || !cooldownSeconds) return
    const id = setTimeout(() => {
      setCooling(null)
    }, cooldownSeconds * 1000)
    return () => {
      clearTimeout(id)
    }
  }, [cooling, cooldownSeconds])

  function run() {
    refresh.mutate(undefined, {
      onError: (e) => {
        if (e instanceof ApiError && e.status === 429) {
          setCooling(e.message)
          return
        }
        toast.add({
          title: t('refresh.failed'),
          description: e.message,
          type: 'error',
        })
      },
    })
  }

  return (
    <div className="flex items-center gap-2">
      <Button
        variant="outline"
        size="sm"
        disabled={
          disabled ||
          refresh.isPending ||
          (cooling !== null && Boolean(cooldownSeconds))
        }
        title={t('refresh.hint')}
        onClick={run}
      >
        <RefreshCwGlassIcon aria-hidden="true" />
        {refresh.isPending ? t('refresh.running') : t('refresh.action')}
      </Button>
      {cooling ? (
        <span role="status" className="text-xs text-muted-foreground">
          {t('refresh.cooldown', { message: cooling })}
        </span>
      ) : null}
    </div>
  )
}

function CopyRow({ label, value }: Readonly<{ label: string; value: string }>) {
  const { t } = useTranslation('stackSync')
  const id = useId()
  const [copied, setCopied] = useState(false)
  return (
    <div className="space-y-1">
      <Label htmlFor={id} className="text-xs">
        {label}
      </Label>
      <div className="flex items-center gap-2">
        <Input
          id={id}
          readOnly
          value={value}
          className="min-w-0 font-mono text-xs"
        />
        <Button
          variant="outline"
          size="icon-sm"
          aria-label={t('webhook.copy', { what: label })}
          onClick={() => {
            void copyText(value, () => {
              setCopied(true)
              window.setTimeout(() => {
                setCopied(false)
              }, COPIED_MS)
            })
          }}
        >
          {copied ? (
            <CheckGlassIcon aria-hidden="true" />
          ) : (
            <CopyGlassIcon aria-hidden="true" />
          )}
        </Button>
        <span role="status" className="sr-only">
          {copied ? t('webhook.copied') : ''}
        </span>
      </div>
    </div>
  )
}

function WebhookSection({
  name,
  secretSet,
  disabled,
}: Readonly<{ name: string; secretSet: boolean; disabled: boolean }>) {
  const { t } = useTranslation('stackSync')
  const rotate = useRotateStackSyncSecret(name)
  const [confirming, setConfirming] = useState(false)
  const [revealed, setRevealed] = useState<StackSyncSecret | null>(null)
  const rotateRef = useRef<HTMLButtonElement>(null)

  function closeReveal() {
    setRevealed(null)
    rotate.reset()
  }

  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <div className="flex items-center gap-2 text-sm">
        <span className="font-medium">{t('webhook.title')}</span>
        <Badge variant={secretSet ? 'success' : 'muted'}>
          {secretSet ? t('webhook.secretSet') : t('webhook.noSecret')}
        </Badge>
      </div>
      <Button
        ref={rotateRef}
        variant="outline"
        size="sm"
        disabled={disabled}
        onClick={() => {
          setConfirming(true)
        }}
      >
        {t('webhook.rotate')}
      </Button>
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('webhook.confirmTitle')}
        description={t('webhook.confirmBody')}
        confirmLabel={t('webhook.confirm')}
        pendingLabel={t('webhook.rotating')}
        pending={rotate.isPending}
        error={rotate.isError ? rotate.error.message : null}
        onConfirm={() => {
          rotate.mutate(undefined, {
            onSuccess: (res) => {
              setConfirming(false)
              setRevealed(res)
            },
          })
        }}
      />
      <ModalShell
        open={revealed !== null}
        onOpenChange={(open) => {
          if (!open) closeReveal()
        }}
        size="md"
        finalFocus={rotateRef}
        focusBody
      >
        <div className="grid gap-4">
          <ModalHeader>
            <DialogTitle>{t('webhook.newTitle')}</DialogTitle>
            <DialogDescription className="flex items-center gap-1.5 text-destructive">
              <TriangleAlertGlassIcon aria-hidden="true" className="size-4" />
              {t('webhook.once')}
            </DialogDescription>
          </ModalHeader>
          {revealed ? (
            <div className="space-y-2">
              <CopyRow label={t('webhook.secret')} value={revealed.secret} />
              <CopyRow label={t('webhook.syncUrl')} value={revealed.sync_url} />
              <CopyRow
                label={t('webhook.refreshUrl')}
                value={revealed.refresh_url}
              />
            </div>
          ) : null}
          <ModalFooter>
            <Button onClick={closeReveal}>{t('webhook.done')}</Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </div>
  )
}

function SyncForm({
  name,
  initial,
  disabled,
}: Readonly<{ name: string; initial: StackSyncConfig; disabled: boolean }>) {
  const { t } = useTranslation('stackSync')
  const put = usePutStackSync(name)
  const [cfg, setCfg] = useState<StackSyncConfig>(initial)
  const set = <K extends keyof StackSyncConfig>(
    k: K,
    v: StackSyncConfig[K],
  ) => {
    setCfg((c) => ({ ...c, [k]: v }))
  }
  const off = disabled || put.isPending

  function save() {
    put.mutate(
      {
        ...cfg,
        credential_ref: cfg.credential_ref?.trim() || undefined,
        apply: cfg.apply,
        prune: cfg.apply && cfg.prune,
        deploy: cfg.apply && cfg.deploy,
      },
      {
        onSuccess: () => {
          toast.add({ title: t('form.saved'), type: 'success' })
        },
        onError: (e) => {
          toast.add({
            title: t('form.saveFailed'),
            description: e.message,
            type: 'error',
          })
        },
      },
    )
  }

  return (
    <form
      className="space-y-2"
      onSubmit={(e) => {
        e.preventDefault()
        save()
      }}
    >
      <div className="grid gap-2 sm:grid-cols-4">
        <div className="sm:col-span-2">
          <Field
            label={t('form.repoUrl')}
            value={cfg.repo_url}
            disabled={off}
            onChange={(v) => {
              set('repo_url', v)
            }}
          />
        </div>
        <Field
          label={t('form.branch')}
          value={cfg.branch}
          disabled={off}
          onChange={(v) => {
            set('branch', v)
          }}
        />
        <Field
          label={t('form.path')}
          value={cfg.path}
          disabled={off}
          onChange={(v) => {
            set('path', v)
          }}
        />
      </div>
      <div className="grid gap-2 sm:grid-cols-4">
        <div className="sm:col-span-2">
          <CredentialField
            repoUrl={cfg.repo_url}
            value={cfg.credential_ref ?? ''}
            disabled={off}
            onChange={(v) => {
              set('credential_ref', v)
            }}
          />
        </div>
        <Field
          label={t('form.interval')}
          type="number"
          value={cfg.interval_seconds ? String(cfg.interval_seconds) : ''}
          disabled={off || cfg.webhook_only}
          onChange={(v) => {
            set('interval_seconds', v === '' ? undefined : Number(v))
          }}
        />
      </div>
      <p className="text-xs text-muted-foreground">
        {t('form.credentialHint')}
      </p>
      <SwitchRow
        label={t('form.webhookOnly')}
        hint={t('form.webhookOnlyHint')}
        checked={cfg.webhook_only}
        disabled={off}
        onChange={(v) => {
          set('webhook_only', v)
        }}
      />
      <SwitchRow
        label={t('form.apply')}
        hint={t('form.applyHint')}
        checked={cfg.apply}
        disabled={off}
        onChange={(v) => {
          setCfg((c) => ({
            ...c,
            apply: v,
            prune: v && c.prune,
            deploy: v && c.deploy,
          }))
        }}
      />
      <SwitchRow
        warn
        label={t('form.prune')}
        hint={cfg.apply ? t('form.pruneHint') : t('form.pruneNeedsApply')}
        checked={cfg.apply && cfg.prune}
        disabled={off || !cfg.apply}
        onChange={(v) => {
          set('prune', v)
        }}
      />
      <SwitchRow
        warn
        label={t('form.deploy')}
        hint={cfg.apply ? t('form.deployHint') : t('form.deployNeedsApply')}
        checked={cfg.apply && cfg.deploy}
        disabled={off || !cfg.apply}
        onChange={(v) => {
          set('deploy', v)
        }}
      />
      <SwitchRow
        label={t('form.enabled')}
        hint={t('form.enabledHint')}
        checked={cfg.enabled}
        disabled={off}
        onChange={(v) => {
          set('enabled', v)
        }}
      />
      <div className="flex items-center justify-between gap-2">
        <p className="text-xs text-muted-foreground">{t('readOnlyNote')}</p>
        <Button type="submit" size="sm" disabled={off}>
          {put.isPending ? t('form.saving') : t('form.save')}
        </Button>
      </div>
    </form>
  )
}

// Hidden when the control plane has no sync support (the GET fails).
export function StackSyncCard({
  name,
  isRoot,
  requireApproval,
  onViewPlan,
}: Readonly<{
  name: string
  isRoot: boolean
  requireApproval: boolean
  onViewPlan?: (rev: number) => void
}>) {
  const { t } = useTranslation('stackSync')
  const query = useQuery(stackSyncQueryOptions(name))
  const info = query.data
  if (
    query.isError &&
    !info &&
    !(
      query.error instanceof ApiError &&
      [403, 404, 501].includes(query.error.status)
    )
  ) {
    return (
      <LoadError
        title={t('title')}
        error={query.error}
        onRetry={() => void query.refetch()}
      />
    )
  }
  if (!info) return null
  const initial = info.config ?? EMPTY

  return (
    <section
      className="space-y-3 rounded-xl border border-border bg-card p-3 shadow-sm"
      aria-label={t('title')}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-semibold">{t('title')}</h3>
        <RefreshButton
          name={name}
          disabled={!isRoot || !info.config?.enabled}
          cooldownSeconds={info.refresh_cooldown_seconds}
        />
      </div>
      <StatusRow info={info} onViewPlan={onViewPlan} />
      {isRoot &&
      info.config?.enabled &&
      !info.config.apply &&
      info.status?.pending &&
      info.status.commit &&
      info.status.plan_hash &&
      info.status.commit !== info.status.applied_commit ? (
        <ApplyHeld name={name} status={info.status} />
      ) : null}
      {requireApproval ? (
        <p className="text-xs text-muted-foreground">
          {t('approval.required')}
        </p>
      ) : null}
      <SyncForm
        key={JSON.stringify(info.config)}
        name={name}
        initial={initial}
        disabled={!isRoot}
      />
      <WebhookSection
        name={name}
        secretSet={info.webhook_secret_set}
        disabled={!isRoot}
      />
      <p className="text-xs text-muted-foreground">{t('secretsRefused')}</p>
      {isRoot ? null : (
        <p className="text-xs text-muted-foreground">{t('rootOnly')}</p>
      )}
    </section>
  )
}
