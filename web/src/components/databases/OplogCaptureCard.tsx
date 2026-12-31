import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { RoleGate } from '@/components/ui/RoleGate'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { formatDate } from '@/lib/format'
import { pickBackupTarget, readLastBackupTarget } from '@/lib/formPrefill'
import { useBackupTargetsOptional } from '../../queries/backupTargets'
import {
  useDisableOplogCapture,
  useEnableOplogCapture,
  useOplogCapture,
  type OplogCapture,
} from '../../queries/oplogCapture'
import type { BackupTarget } from '../../types/backupTarget'
import type { DatabaseResource } from '../../types/databaseDetail'
import { ApiErrorAlert } from '../ApiErrorAlert'
import { BrandTile } from '../BrandLogoBadge'
import { OplogRestoreForm } from './OplogRestoreForm'
import { SetupLink } from '@/components/SetupLink'

// The server accepts only S3 compatible targets for oplog capture.
const S3_PROVIDERS = new Set(['aws', 'r2', 'custom'])
const MAX_RETENTION_DAYS = 3650
const BRAND_NAME = 'MongoDB'

export function OplogCaptureCard({ database }: { database: DatabaseResource }) {
  const { t } = useTranslation('oplog')
  const status = useOplogCapture(database.name)
  const targets = (useBackupTargetsOptional().data ?? []).filter((x) =>
    S3_PROVIDERS.has(x.provider),
  )

  return (
    <Card>
      <CardHeader className="flex flex-row items-center gap-2">
        <BrandTile name="mongodb" label={BRAND_NAME} size="sm" />
        <CardTitle>{t('oplog.title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        <p className="text-sm text-muted-foreground">
          {t('oplog.description')}
        </p>
        <p className="text-sm font-medium text-foreground">
          {t('oplog.restoreNote')}
        </p>
        {status.isLoading ? <Skeleton className="h-16 w-full" /> : null}
        {status.isError ? <ApiErrorAlert error={status.error} /> : null}
        {status.data?.enabled ? <CapturedRange capture={status.data} /> : null}
        {status.data ? (
          <OplogRestoreForm
            databaseName={database.name}
            capture={status.data}
          />
        ) : null}
        {status.data ? (
          <OplogForm
            key={`${status.data.target_id ?? ''}:${status.data.retention_days ?? ''}`}
            database={database}
            capture={status.data}
            targets={targets}
          />
        ) : null}
      </CardContent>
    </Card>
  )
}

function CapturedRange({ capture }: { capture: OplogCapture }) {
  const { t } = useTranslation('oplog')
  const gaps = capture.gaps ?? []
  const shipError = capture.shipping?.last_error
  return (
    <div className="space-y-3">
      <dl className="grid grid-cols-1 gap-3 text-sm sm:grid-cols-2">
        <div>
          <dt className="text-xs text-muted-foreground uppercase">
            {t('oplog.enabledSince')}
          </dt>
          <dd className="mt-1 text-foreground">
            {formatDate(capture.enabled_at, '-')}
          </dd>
        </div>
        <div>
          <dt className="text-xs text-muted-foreground uppercase">
            {t('oplog.range')}
          </dt>
          <dd className="mt-1 text-foreground">
            {capture.captured_start
              ? t('oplog.span', {
                  from: formatDate(capture.captured_start, '-'),
                  to: formatDate(capture.captured_end, '-'),
                })
              : t('oplog.nothingYet')}
          </dd>
        </div>
      </dl>
      {gaps.length > 0 ? (
        <Alert variant="destructive">
          <AlertDescription>
            <p>{t('oplog.gaps', { count: gaps.length })}</p>
            <ul className="list-disc pl-4">
              {gaps.map((g) => (
                <li key={g.from}>
                  {t('oplog.span', {
                    from: formatDate(g.from, '-'),
                    to: formatDate(g.to, '-'),
                  })}
                </li>
              ))}
            </ul>
          </AlertDescription>
        </Alert>
      ) : null}
      {capture.window_error ? (
        <Alert variant="destructive">
          <AlertDescription className="break-words">
            {t('oplog.windowError', { error: capture.window_error })}
          </AlertDescription>
        </Alert>
      ) : null}
      {shipError ? (
        <Alert variant="destructive">
          <AlertDescription className="break-words">
            {t('oplog.shipError', { error: shipError })}
          </AlertDescription>
        </Alert>
      ) : null}
    </div>
  )
}

function OplogForm({
  database,
  capture,
  targets,
}: {
  database: DatabaseResource
  capture: OplogCapture
  targets: BackupTarget[]
}) {
  const { t } = useTranslation('oplog')
  const enable = useEnableOplogCapture(database.name)
  const disable = useDisableOplogCapture(database.name)
  const [chosen, setChosen] = useState<string>()
  const [days, setDays] = useState(String(capture.retention_days ?? ''))
  // Targets load after the card, so the default is derived until one is picked.
  const preferred = [capture.target_id, database.backup_target_id].find((id) =>
    targets.some((x) => x.id === id),
  )
  const targetId =
    chosen ??
    preferred ??
    (pickBackupTarget(targets, readLastBackupTarget()) || targets[0]?.id) ??
    ''
  // The server keeps the old number when it is omitted, so empty cannot save one.
  const daysValid =
    days === ''
      ? !(capture.enabled && capture.retention_days)
      : /^\d+$/.test(days) &&
        Number(days) >= 1 &&
        Number(days) <= MAX_RETENTION_DAYS
  const remoteNode = database.node_is_local === false
  const dirty =
    targetId !== (capture.target_id ?? '') ||
    days !== String(capture.retention_days ?? '')
  const ready = targetId !== '' && daysValid
  const request = {
    target_id: targetId,
    retention_days: days === '' ? undefined : Number(days),
  }

  function save(close?: () => void) {
    enable.mutate(request, {
      onSuccess: () => {
        close?.()
        toast.add({
          title: capture.enabled ? t('oplog.saved') : t('oplog.enabled'),
          type: 'success',
        })
      },
    })
  }

  if (!capture.enabled && remoteNode) {
    return (
      <p className="text-sm text-muted-foreground">{t('oplog.remoteNode')}</p>
    )
  }

  return (
    <div className="space-y-3">
      {targets.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('oplog.noTargets')}{' '}
          <SetupLink to="/settings/backup-targets" labelKey="addBackupTarget" />
        </p>
      ) : (
        <div className="flex flex-wrap items-start gap-3">
          <div className="w-full space-y-1 sm:w-64">
            <Label htmlFor="oplog-target">{t('oplog.target')}</Label>
            <NativeSelect
              id="oplog-target"
              value={targetId}
              onChange={(e) => {
                setChosen(e.target.value)
              }}
            >
              {targets.map((x) => (
                <option key={x.id} value={x.id}>
                  {x.name}
                </option>
              ))}
            </NativeSelect>
          </div>
          <div className="w-full space-y-1 sm:w-44">
            <Label htmlFor="oplog-days">{t('oplog.retention')}</Label>
            <Input
              id="oplog-days"
              inputMode="numeric"
              value={days}
              aria-invalid={!daysValid}
              aria-describedby="oplog-days-hint"
              onChange={(e) => {
                setDays(e.target.value)
              }}
            />
            <p id="oplog-days-hint" className="text-xs text-muted-foreground">
              {daysValid
                ? t('oplog.retentionHint')
                : t('oplog.retentionInvalid', { max: MAX_RETENTION_DAYS })}
            </p>
          </div>
        </div>
      )}
      {capture.enabled ? (
        <p className="text-xs text-muted-foreground">{t('oplog.newTarget')}</p>
      ) : null}
      {capture.enabled && enable.isError ? (
        <ApiErrorAlert error={enable.error} />
      ) : null}

      <div className="flex flex-wrap gap-2">
        {capture.enabled ? (
          <>
            <RoleGate ability="write:sensitive">
              <Button
                type="button"
                size="sm"
                disabled={!dirty || !ready || enable.isPending}
                onClick={() => {
                  save()
                }}
              >
                {t('oplog.save')}
              </Button>
            </RoleGate>
            <ConfirmAction
              title={t('oplog.disableTitle', { name: database.name })}
              consequences={[
                t('oplog.disableRestart'),
                t('oplog.disableApps'),
                t('oplog.disableKeeps'),
              ]}
              confirmLabel={t('oplog.disableConfirm')}
              pending={disable.isPending}
              error={disable.isError ? disable.error.message : null}
              onOpenChange={() => {
                disable.reset()
              }}
              onConfirm={(close) => {
                disable.mutate(undefined, {
                  onSuccess: () => {
                    close()
                    toast.add({
                      title: t('oplog.disabled'),
                      description: t('oplog.disableApps'),
                      type: 'success',
                    })
                  },
                })
              }}
              trigger={(open) => (
                <RoleGate ability="write:sensitive">
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={open}
                  >
                    {t('oplog.disable')}
                  </Button>
                </RoleGate>
              )}
            />
          </>
        ) : (
          <ConfirmAction
            title={t('oplog.enableTitle', { name: database.name })}
            consequences={[t('oplog.enableRestart'), t('oplog.restoreNote')]}
            confirmLabel={t('oplog.enableConfirm')}
            pending={enable.isPending}
            error={enable.isError ? enable.error.message : null}
            onOpenChange={() => {
              enable.reset()
            }}
            onConfirm={save}
            trigger={(open) => (
              <RoleGate ability="write:sensitive">
                <Button
                  type="button"
                  size="sm"
                  disabled={!ready}
                  onClick={open}
                >
                  {t('oplog.enable')}
                </Button>
              </RoleGate>
            )}
          />
        )}
      </div>
    </div>
  )
}

// ref: ad505d7cb9c7
