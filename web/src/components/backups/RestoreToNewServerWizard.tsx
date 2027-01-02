import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { SetupLink } from '@/components/SetupLink'
import { LoadError } from '@/components/LoadError'
import { Skeleton } from '@/components/ui/skeleton'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Field, FieldHint, FieldLabel } from '@/components/ui/field'
import { ModalShell } from '@/components/ui/modal-shell'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  useRestoreAppProgress,
  useRestoreAppToNode,
} from '../../queries/backupProtection'
import { useNodeListOptional } from '../../queries/nodes'
import type { AppRestoreToNodeResponse } from '../../types/backupProtection'
import {
  loadRestoreRun,
  saveRestoreRun,
  type RestoreItemState,
} from './restoreProgress'

type Step = 'choose' | 'review' | 'progress'

const STATUS_VARIANT: Record<
  RestoreItemState,
  'info' | 'success' | 'destructive' | 'muted'
> = {
  planned: 'info',
  started: 'info',
  done: 'success',
  failed: 'destructive',
  skipped: 'muted',
}

/** RestoreToNewServerWizard restores an app, its volumes and databases onto another node from the latest backups. */
export function RestoreToNewServerWizard({
  apps,
  open,
  onOpenChange,
}: {
  apps: string[]
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation('backups')
  const nodes = useNodeListOptional()
  const [saved] = useState(loadRestoreRun)
  const [step, setStep] = useState<Step>(saved ? 'progress' : 'choose')
  const [app, setApp] = useState(saved?.app ?? '')
  const [nodeId, setNodeId] = useState(saved?.node_id ?? '')
  const [plan, setPlan] = useState<AppRestoreToNodeResponse | null>(saved)
  const restore = useRestoreAppToNode(app)
  const items = useRestoreAppProgress(app, plan?.items ?? [])

  const nodeList = nodes.data ?? []
  const nodeName = nodeList.find((n) => n.id === nodeId)?.name ?? nodeId
  const restorable = items.filter((i) => i.status !== 'skipped')
  const running = items.filter((i) => i.status === 'started').length
  const failed = items.filter((i) => i.status === 'failed').length

  function reset() {
    saveRestoreRun(null)
    setStep('choose')
    setApp('')
    setNodeId('')
    setPlan(null)
    restore.reset()
  }

  // A run that is still restoring stays for the next time the dialog opens.
  function close(next: boolean) {
    onOpenChange(next)
    if (!next && !(step === 'progress' && running > 0)) reset()
  }

  function review() {
    restore.mutate(
      { node_id: nodeId, dry_run: true },
      {
        onSuccess: (res) => {
          setPlan(res)
          setStep('review')
        },
      },
    )
  }

  function confirm() {
    restore.mutate(
      { node_id: nodeId },
      {
        onSuccess: (res) => {
          saveRestoreRun(res)
          setPlan(res)
          setStep('progress')
        },
      },
    )
  }

  // The server plan does not skip restored items, so the button says so.
  function runAgain() {
    saveRestoreRun(null)
    restore.reset()
    review()
  }

  const summary =
    running > 0
      ? t('newServer.restoring', { count: running })
      : failed > 0
        ? t('newServer.failedCount', { count: failed })
        : t('newServer.allDone')

  return (
    <ModalShell
      open={open}
      onOpenChange={close}
      size="md"
      title={t('newServer.title')}
      subtitle={t('newServer.description')}
      footerStatus={
        step === 'progress' ? <span role="status">{summary}</span> : undefined
      }
      footer={
        <>
          {step === 'choose' ? (
            <>
              <Button
                variant="outline"
                onClick={() => {
                  close(false)
                }}
              >
                {t('newServer.cancel')}
              </Button>
              <Button
                disabled={!app || !nodeId || restore.isPending}
                onClick={review}
              >
                {t('newServer.next')}
              </Button>
            </>
          ) : step === 'review' ? (
            <>
              <Button
                variant="outline"
                onClick={() => {
                  restore.reset()
                  setStep('choose')
                }}
              >
                {t('newServer.back')}
              </Button>
              <Button
                disabled={restorable.length === 0 || restore.isPending}
                onClick={confirm}
              >
                {t('newServer.confirm')}
              </Button>
            </>
          ) : (
            <>
              <Button
                variant="outline"
                render={<Link to="/apps/$name" params={{ name: app }} />}
              >
                {t('newServer.openApp')}
              </Button>
              <Button
                variant="outline"
                render={
                  <Link to="/apps/$name/domains" params={{ name: app }} />
                }
              >
                {t('newServer.checkDomain')}
              </Button>
              {failed > 0 && running === 0 ? (
                <Button
                  variant="outline"
                  disabled={restore.isPending}
                  onClick={runAgain}
                >
                  {t('newServer.runAgain')}
                </Button>
              ) : null}
              <Button
                onClick={() => {
                  close(false)
                }}
              >
                {t('newServer.done')}
              </Button>
            </>
          )}
        </>
      }
    >
      {step === 'choose' ? (
        <div className="space-y-3">
          <Field>
            <FieldLabel>{t('newServer.app')}</FieldLabel>
            {apps.length === 0 ? (
              <FieldHint>{t('newServer.noApps')}</FieldHint>
            ) : (
              <Select
                value={app || null}
                onValueChange={(v) => {
                  setApp(v ?? '')
                }}
              >
                <SelectTrigger aria-label={t('newServer.app')}>
                  <SelectValue placeholder={t('newServer.appPlaceholder')} />
                </SelectTrigger>
                <SelectContent>
                  {apps.map((a) => (
                    <SelectItem key={a} value={a}>
                      {a}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
          </Field>
          <Field>
            <FieldLabel>{t('newServer.node')}</FieldLabel>
            {nodes.isLoadingError ? (
              <LoadError
                error={nodes.error}
                onRetry={() => void nodes.refetch()}
              />
            ) : nodes.isPending ? (
              <Skeleton className="h-9 w-full" />
            ) : nodeList.length === 0 ? (
              <FieldHint>{t('newServer.noNodes')}</FieldHint>
            ) : (
              <Select
                value={nodeId || null}
                onValueChange={(v) => {
                  setNodeId(v ?? '')
                }}
              >
                <SelectTrigger aria-label={t('newServer.node')}>
                  <SelectValue placeholder={t('newServer.nodePlaceholder')} />
                </SelectTrigger>
                <SelectContent>
                  {nodeList.map((n) => (
                    <SelectItem
                      key={n.id}
                      value={n.id}
                      disabled={n.status === 'offline'}
                    >
                      {n.status === 'offline'
                        ? t('newServer.nodeOffline', { name: n.name })
                        : n.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
            {nodes.isSuccess && nodeList.length <= 1 ? (
              <FieldHint>
                <SetupLink to="/nodes" labelKey="addServer" />
              </FieldHint>
            ) : null}
          </Field>
          {restore.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {t('newServer.planFailed', { error: restore.error.message })}
            </p>
          ) : null}
        </div>
      ) : (
        <div className="space-y-3">
          {step === 'review' ? (
            <p className="text-sm">
              {items.length === 0
                ? t('newServer.reviewEmpty')
                : t('newServer.review', { node: nodeName })}
            </p>
          ) : null}
          <ul className="space-y-2">
            {items.map((i) => (
              <li
                key={`${i.kind}:${i.source}`}
                className="flex items-start justify-between gap-3 rounded-md border p-2 text-sm"
              >
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-medium">{i.source}</span>
                    <Badge variant="outline">
                      {t(`newServer.kind.${i.kind}`)}
                    </Badge>
                  </div>
                  {i.new_name ? (
                    <p className="text-sm text-muted-foreground">
                      {t('newServer.asName', { name: i.new_name })}
                    </p>
                  ) : null}
                  {i.reason ? (
                    <p
                      className={
                        i.status === 'failed'
                          ? 'text-sm break-words text-destructive'
                          : 'text-sm break-words text-muted-foreground'
                      }
                    >
                      {i.reason}
                    </p>
                  ) : null}
                </div>
                <Badge variant={STATUS_VARIANT[i.status]}>
                  {t(`newServer.status.${i.status}`)}
                </Badge>
              </li>
            ))}
          </ul>
          {step === 'review' && restorable.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              {t('newServer.nothingRestorable')}
            </p>
          ) : null}
          {step === 'progress' && restore.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {t('newServer.planFailed', { error: restore.error.message })}
            </p>
          ) : null}
          {step === 'review' && restore.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {t('newServer.startFailed', { error: restore.error.message })}
            </p>
          ) : null}
        </div>
      )}
    </ModalShell>
  )
}
