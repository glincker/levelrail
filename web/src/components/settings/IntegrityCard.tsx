import { LoadError } from '@/components/LoadError'
import { isHiddenError } from '@/lib/attentionIncomplete'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { DatabaseGlassIcon } from '@thesvg/ui-react'
import { InfoTip } from '@/components/kit/InfoTip'
import { Badge } from '@/components/ui/badge'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '@/hooks/useIsRoot'
import {
  useCancelRestore,
  useCheckIntegrity,
  useIntegrity,
  useStageRestore,
  type IntegrityCandidate,
} from '../../queries/dbIntegrity'
import {
  useRestartControlPlane,
  useSystemRestartInfo,
} from '../../queries/systemRestart'
import { useStepUpGate } from '../../hooks/useStepUpGate'
import { StepUpDialog } from '../env/StepUpDialog'
import { formatDateTime } from '@/lib/formatDate'
import { TruncatedText } from '@/components/ui/TruncatedText'

export function IntegrityCard() {
  const { t } = useTranslation('settings')
  const isRoot = useIsRoot()
  const { data, error, refetch } = useIntegrity()
  const check = useCheckIntegrity()
  const stage = useStageRestore()
  const cancel = useCancelRestore()
  const restart = useRestartControlPlane()
  const { data: restartInfo } = useSystemRestartInfo()
  const [target, setTarget] = useState<IntegrityCandidate | null>(null)
  const [restarting, setRestarting] = useState(false)
  const gate = useStepUpGate((e) =>
    toast.add({
      title: e instanceof Error ? e.message : String(e),
      type: 'error',
    }),
  )

  if (error && !data && !isHiddenError(error)) {
    return (
      <section className="rounded-lg border border-border p-4">
        <LoadError
          title={t('controlPlaneHealth.integrity.title')}
          error={error}
          onRetry={() => void refetch()}
        />
      </section>
    )
  }
  if (!data) return null

  const runCheck = (full: boolean) =>
    check.mutate(full, {
      onSuccess: (s) =>
        toast.add({
          title: t(
            s.healthy
              ? 'controlPlaneHealth.integrity.checkOk'
              : 'controlPlaneHealth.integrity.checkBad',
          ),
          type: s.healthy ? 'success' : 'error',
        }),
      onError: (e) =>
        toast.add({
          title: t('controlPlaneHealth.fixFailed'),
          description: e.message,
          type: 'error',
        }),
    })

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex flex-wrap items-center gap-2">
          <DatabaseGlassIcon size="1.4em" />
          {t('controlPlaneHealth.integrity.title')}
          <Badge variant={data.status.healthy ? 'success' : 'destructive'}>
            {t(
              data.status.healthy
                ? 'controlPlaneHealth.integrity.ok'
                : 'controlPlaneHealth.integrity.damaged',
            )}
          </Badge>
          <InfoTip compact>
            {t('controlPlaneHealth.fixViaCli')}
            <code className="block font-mono">
              system integrity --restore latest
            </code>
          </InfoTip>
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        <p className="text-sm text-muted-foreground">
          {data.status.checks === 0
            ? t('controlPlaneHealth.integrity.notYet')
            : t('controlPlaneHealth.integrity.last', {
                when: formatDateTime(new Date(data.status.checked_at)),
                mode: t(
                  `controlPlaneHealth.integrity.mode.${data.status.mode}`,
                ),
              })}
        </p>
        {data.status.error ? (
          <Banner variant="critical" title={data.status.error} />
        ) : null}
        {data.pending ? (
          <Banner
            variant="warning"
            title={t('controlPlaneHealth.integrity.pending', {
              name: data.pending.name,
            })}
            action={
              isRoot ? (
                <div className="flex flex-wrap gap-2">
                  {restartInfo?.supported ? (
                    <Button
                      size="sm"
                      disabled={restart.isPending}
                      onClick={() => setRestarting(true)}
                    >
                      {t('controlPlaneHealth.integrity.restartNow')}
                    </Button>
                  ) : null}
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={cancel.isPending}
                    onClick={() => cancel.mutate()}
                  >
                    {t('controlPlaneHealth.integrity.cancelRestore')}
                  </Button>
                </div>
              ) : undefined
            }
          />
        ) : null}
        {isRoot ? (
          <div className="flex flex-wrap gap-2">
            <Button
              size="sm"
              variant="outline"
              disabled={check.isPending}
              onClick={() => runCheck(false)}
            >
              {t('controlPlaneHealth.integrity.checkQuick')}
            </Button>
            <Button
              size="sm"
              variant="outline"
              disabled={check.isPending}
              onClick={() => runCheck(true)}
            >
              {t('controlPlaneHealth.integrity.checkFull')}
            </Button>
          </div>
        ) : null}
        <div className="space-y-2">
          <p className="text-sm font-medium">
            {t('controlPlaneHealth.integrity.snapshots')}
          </p>
          {data.candidates.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              {t('controlPlaneHealth.integrity.noSnapshots')}
            </p>
          ) : (
            data.candidates.map((c) => (
              <div
                key={c.name}
                className="flex flex-wrap items-center justify-between gap-2 text-sm"
              >
                <TruncatedText
                  as="span"
                  text={c.name}
                  className="min-w-0 truncate font-mono text-sm"
                />
                <span className="flex items-center gap-2">
                  <Badge variant={c.verified ? 'success' : 'warning'}>
                    {t(
                      c.verified
                        ? 'controlPlaneHealth.integrity.verified'
                        : 'controlPlaneHealth.integrity.unverified',
                    )}
                  </Badge>
                  {isRoot ? (
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => setTarget(c)}
                    >
                      {t('controlPlaneHealth.integrity.restore')}
                    </Button>
                  ) : null}
                </span>
              </div>
            ))
          )}
        </div>
      </CardContent>
      <ConfirmDialog
        open={target !== null}
        onOpenChange={(open) => {
          if (!open) setTarget(null)
        }}
        title={t('controlPlaneHealth.integrity.confirmTitle', {
          name: target?.name ?? '',
        })}
        description={t('controlPlaneHealth.integrity.confirmDescription')}
        consequences={[
          t('controlPlaneHealth.integrity.consequenceKept'),
          t('controlPlaneHealth.integrity.consequenceRestart'),
        ]}
        confirmLabel={t('controlPlaneHealth.integrity.restore')}
        tone="destructive"
        pending={stage.isPending}
        error={stage.error?.message ?? null}
        onConfirm={() => {
          if (!target) return
          const name = target.name
          void gate.guard(
            { action: 'manage', app: 'integrity-restore' },
            async () => {
              await stage.mutateAsync(name)
              toast.add({
                title: t('controlPlaneHealth.integrity.staged'),
                type: 'success',
              })
              setTarget(null)
            },
          )
        }}
      />
      <ConfirmDialog
        open={restarting && !!data.pending}
        onOpenChange={setRestarting}
        title={t('controlPlaneHealth.integrity.restartTitle', {
          name: data.pending?.name ?? '',
        })}
        description={t('controlPlaneHealth.integrity.restartBody')}
        confirmLabel={t('controlPlaneHealth.integrity.restartNow')}
        tone="destructive"
        onConfirm={() => {
          setRestarting(false)
          restart.mutate()
        }}
      />
      <StepUpDialog
        scope={gate.pending?.scope ?? null}
        onVerified={() => {
          void gate.onVerified()
        }}
        onCancel={gate.cancel}
      />
    </Card>
  )
}
