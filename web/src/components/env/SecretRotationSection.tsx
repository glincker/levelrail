import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { RefreshCwGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EmptyState } from '@/components/ui/empty-state'
import { toast } from '@/components/ui/toast'
import { useSecretKeys } from '../../queries/secrets'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import { secretExpiryState } from '../../lib/secretExpiry'
import { SecretExpiryControl } from './SecretExpiryControl'
import {
  useAppRotationPolicies,
  useDeleteRotationPolicy,
  useRotateNow,
  useRotateSecretValue,
  useSetRotationPolicy,
  type RotationPolicy,
  type RotationStatus,
} from '../../queries/secretRotation'
import { formatDate } from '../../lib/format'
import { useRestartApp } from '../../queries/apps'
import { useAbilities } from '@/hooks/useAbilities'
import { useCanWriteSensitive } from '../../hooks/useCanWriteSensitive'
import { SecretBuildTimeToggle } from './SecretBuildTimeToggle'
import { RotateValueDialog } from './RotateValueDialog'
import { RotationPolicyDialog } from './RotationPolicyDialog'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { LoadError } from '../LoadError'

const PREVIOUS_SUFFIX = '_PREVIOUS'
const EXPIRY_WARN_KEY = 'secrets.expiry_warn_days'

type BadgeVariant = 'success' | 'warning' | 'destructive' | 'muted'

const STATUS_VARIANT: Record<RotationStatus, BadgeVariant> = {
  ok: 'success',
  due_soon: 'warning',
  overdue: 'destructive',
  unknown: 'muted',
}

export function RotationStatusBadge({ policy }: { policy: RotationPolicy }) {
  const { t } = useTranslation('secretRotation')
  if (policy.state === 'restart_failed' || policy.state === 'failed') {
    return <Badge variant="destructive">{t(`state.${policy.state}`)}</Badge>
  }
  if (policy.state === 'restart_pending') {
    return <Badge variant="warning">{t('state.restart_pending')}</Badge>
  }
  return (
    <Badge variant={STATUS_VARIANT[policy.status]}>
      {t(`status.${policy.status}`)}
    </Badge>
  )
}

export function SecretRotationSection({ appName }: { appName: string }) {
  const { t } = useTranslation('secretRotation')
  const keys = useSecretKeys(appName)
  const policies = useAppRotationPolicies(appName)
  const save = useSetRotationPolicy(appName)
  const remove = useDeleteRotationPolicy(appName)
  const rotate = useRotateNow(appName)
  const [editing, setEditing] = useState<string | null>(null)
  const [rotating, setRotating] = useState<string | null>(null)
  const [replacing, setReplacing] = useState<string | null>(null)
  const [needsRedeploy, setNeedsRedeploy] = useState<string | null>(null)
  const replace = useRotateSecretValue(appName)
  const redeploy = useRestartApp()
  const canEditBuild = useCanWriteSensitive()
  const { can } = useAbilities()
  const [onlySoon, setOnlySoon] = useState(false)
  const warnSetting = useRuntimeSettings([EXPIRY_WARN_KEY]).data?.settings.find(
    (x) => x.key === EXPIRY_WARN_KEY,
  )
  const parsedWarn = Number.parseInt(String(warnSetting?.value ?? ''), 10)
  const warnDays = Number.isNaN(parsedWarn) ? undefined : parsedWarn

  const byKey = useMemo(
    () => new Map((policies.data ?? []).map((p) => [p.key, p])),
    [policies.data],
  )
  const nonPrevious = (keys.data ?? []).filter(
    (k) => !k.key.endsWith(PREVIOUS_SUFFIX),
  )
  const [now] = useState(() => Date.now())
  const soon = nonPrevious.filter((k) => {
    const st = secretExpiryState(k.expiresAt, warnDays, now)
    return st === 'soon' || st === 'expired'
  })
  const visible = onlySoon ? soon : nonPrevious
  const secretKeys = visible.map((k) => k.key)
  const buildEnabled = new Map(visible.map((k) => [k.key, k.buildTime]))
  const expiresAt = new Map(visible.map((k) => [k.key, k.expiresAt]))
  const anyBuildEnabled = visible.some((k) => k.buildTime)

  const rotateMessage = (key: string) =>
    toast.add({
      title: t('toast.rotated', { key, app: appName }),
      type: 'success',
    })

  const failed = [keys, policies].find((q) => !q.data && q.error)
  if (failed) {
    return (
      <LoadError error={failed.error} onRetry={() => void failed.refetch()} />
    )
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
        <CardDescription>{t('description')}</CardDescription>
        {warnDays === undefined ? null : (
          <Button
            type="button"
            size="sm"
            variant={onlySoon ? 'default' : 'outline'}
            className="w-fit"
            aria-pressed={onlySoon}
            onClick={() => {
              setOnlySoon((v) => !v)
            }}
          >
            {t('expiry.filterCount', { count: soon.length })}
          </Button>
        )}
        {anyBuildEnabled ? (
          <p className="text-xs text-muted-foreground">
            {t('buildTime.listHint')}
          </p>
        ) : null}
      </CardHeader>
      <CardContent className="space-y-3">
        {needsRedeploy ? (
          <Alert>
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertTitle>
              {t('redeploy.title', { key: needsRedeploy })}
            </AlertTitle>
            <AlertDescription className="space-y-2">
              <p>{t('redeploy.description', { app: appName })}</p>
              {redeploy.error ? (
                <p role="alert" className="text-destructive">
                  {redeploy.error.message}
                </p>
              ) : null}
              <div className="flex gap-2">
                <Button
                  type="button"
                  size="sm"
                  writeAction
                  disabled={redeploy.isPending}
                  onClick={() => {
                    redeploy.mutate(appName, {
                      onSuccess: () => {
                        setNeedsRedeploy(null)
                        toast.add({
                          title: t('redeploy.done', { app: appName }),
                          type: 'success',
                        })
                      },
                    })
                  }}
                >
                  {redeploy.isPending
                    ? t('redeploy.pending')
                    : t('redeploy.button', { app: appName })}
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  onClick={() => {
                    setNeedsRedeploy(null)
                  }}
                >
                  {t('redeploy.dismiss')}
                </Button>
              </div>
            </AlertDescription>
          </Alert>
        ) : null}
        {secretKeys.length === 0 ? (
          <EmptyState
            icon={<RefreshCwGlassIcon size="1.4em" />}
            title={onlySoon ? t('expiry.filter') : t('empty.title')}
            description={
              onlySoon ? t('expiry.filterEmpty') : t('empty.description')
            }
          />
        ) : (
          <ul className="divide-y divide-border rounded-lg border border-border">
            {secretKeys.map((key) => {
              const policy = byKey.get(key)
              return (
                <li
                  key={key}
                  className="flex flex-wrap items-center justify-between gap-3 px-3 py-2"
                >
                  <div className="min-w-0 space-y-0.5">
                    <TruncatedText
                      as="p"
                      text={key}
                      className="truncate font-mono text-sm"
                    />
                    <p className="text-xs text-muted-foreground">
                      {policy
                        ? `${t('policySummary', { days: policy.interval_days })} · ${
                            policy.auto_rotate
                              ? t('autoSummary', { hours: policy.grace_hours })
                              : t('manualSummary')
                          } · ${t('columns.nextDue')}: ${formatDate(policy.next_due_at, t('unknownDate'))}`
                        : t('noPolicy')}
                    </p>
                    <p className="text-xs text-muted-foreground">
                      {policy?.last_rotated_at
                        ? t('rotateValue.lastRotated', {
                            date: formatDate(
                              policy.last_rotated_at,
                              t('unknownDate'),
                            ),
                          })
                        : t('rotateValue.neverRotated')}
                      {policy?.previous_expires_at
                        ? ` · ${t('rotateValue.graceUntil', {
                            date: formatDate(
                              policy.previous_expires_at,
                              t('unknownDate'),
                            ),
                          })}`
                        : ''}
                    </p>
                    {policy?.last_error ? (
                      <p role="alert" className="text-xs text-destructive">
                        {policy.last_error}
                      </p>
                    ) : null}
                  </div>
                  <div className="flex flex-wrap items-center gap-2">
                    <SecretExpiryControl
                      appName={appName}
                      secretKey={key}
                      expiresAt={expiresAt.get(key)}
                      warnDays={warnDays}
                      canEdit={can('write')}
                    />
                    <SecretBuildTimeToggle
                      appName={appName}
                      secretKey={key}
                      enabled={buildEnabled.get(key) === true}
                      canEdit={canEditBuild}
                    />
                    {policy ? <RotationStatusBadge policy={policy} /> : null}
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      writeAction
                      onClick={() => {
                        setReplacing(key)
                      }}
                    >
                      {t('actions.rotate')}
                    </Button>

                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      onClick={() => {
                        setEditing(key)
                      }}
                    >
                      {policy
                        ? t('actions.editPolicy')
                        : t('actions.setPolicy')}
                    </Button>
                    {policy?.auto_rotate ? (
                      <Button
                        type="button"
                        size="sm"
                        onClick={() => {
                          setRotating(key)
                        }}
                      >
                        {policy.state === 'restart_failed'
                          ? t('actions.retry')
                          : t('actions.rotateNow')}
                      </Button>
                    ) : null}
                    {policy ? (
                      <ConfirmAction
                        trigger={(openConfirm) => (
                          <Button
                            type="button"
                            size="sm"
                            variant="ghost"
                            onClick={openConfirm}
                          >
                            {t('actions.remove')}
                          </Button>
                        )}
                        title={t('remove.title', { key })}
                        consequences={[t('remove.consequence')]}
                        confirmLabel={t('actions.remove')}
                        pending={remove.isPending}
                        onConfirm={(close) => {
                          remove.mutate(key, {
                            onSuccess: () => {
                              close()
                              toast.add({
                                title: t('toast.removed', { key }),
                                type: 'success',
                              })
                            },
                            onError: (e) =>
                              toast.add({ title: e.message, type: 'error' }),
                          })
                        }}
                      />
                    ) : null}
                  </div>
                </li>
              )
            })}
          </ul>
        )}
      </CardContent>

      {editing ? (
        <RotationPolicyDialog
          key={editing}
          secretKey={editing}
          policy={byKey.get(editing)}
          pending={save.isPending}
          error={save.error ? save.error.message : null}
          onClose={() => {
            save.reset()
            setEditing(null)
          }}
          onSave={(input) => {
            const key = editing
            save.mutate(
              { key, ...input },
              {
                onSuccess: () => {
                  setEditing(null)
                  toast.add({
                    title: t('toast.saved', { key }),
                    type: 'success',
                  })
                },
              },
            )
          }}
        />
      ) : null}

      <RotateValueDialog
        open={replacing !== null}
        onOpenChange={(open) => {
          if (!open) {
            replace.reset()
            setReplacing(null)
          }
        }}
        title={t('rotateValue.title', { key: replacing ?? '' })}
        description={t('rotateValue.description', { key: replacing ?? '' })}
        consequences={[
          t('rotateValue.consequenceNoRestart'),
          t('rotateValue.consequenceAudit'),
        ]}
        valueLabel={t('rotateValue.valueLabel')}
        valueHint={t('rotateValue.valueHint')}
        pending={replace.isPending}
        error={replace.error ? replace.error.message : null}
        onSubmit={(value) => {
          if (!replacing) return
          const key = replacing
          replace.mutate(
            { key, value },
            {
              onSuccess: () => {
                setReplacing(null)
                setNeedsRedeploy(key)
              },
            },
          )
        }}
      />

      <ConfirmDialog
        open={rotating !== null}
        onOpenChange={(open) => {
          if (!open) {
            rotate.reset()
            setRotating(null)
          }
        }}
        title={t('confirm.title', { key: rotating ?? '' })}
        description={t('confirm.description')}
        consequences={[
          t('confirm.consequenceRestart'),
          t('confirm.consequenceGrace', { key: rotating ?? '' }),
        ]}
        confirmLabel={t('confirm.confirm')}
        pendingLabel={t('confirm.pending')}
        pending={rotate.isPending}
        error={rotate.error ? rotate.error.message : null}
        onConfirm={() => {
          if (!rotating) return
          const key = rotating
          rotate.mutate(key, {
            onSuccess: () => {
              setRotating(null)
              rotateMessage(key)
            },
          })
        }}
      />
    </Card>
  )
}
