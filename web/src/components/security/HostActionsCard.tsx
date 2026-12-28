import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { CodeBlock } from '@/components/ui/code-block'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { toast } from '@/components/ui/toast'
import { useStepUpGate } from '../../hooks/useStepUpGate'
import {
  hostActionStepUp,
  hostActionKeys,
  hostActionsQueryOptions,
  postHostAction,
  type HostActionBody,
  type HostActionPath,
  type HostActionResult,
} from '../../queries/hostActions'
import { StepUpDialog } from '../env/StepUpDialog'
import { formatDateTime } from '@/lib/formatDate'

interface Pending {
  path: HostActionPath
  body: HostActionBody
  word: string
  label: string
}

export function HostActionsCard() {
  const { t } = useTranslation('hostActions')
  const queryClient = useQueryClient()
  const { data, error } = useQuery(hostActionsQueryOptions())
  const [pending, setPending] = useState<Pending | null>(null)
  const [preview, setPreview] = useState<HostActionResult | null>(null)
  const [delay, setDelay] = useState('1')
  const [nofile, setNofile] = useState('')
  const [liveRestore, setLiveRestore] = useState(false)
  const [skipBackup, setSkipBackup] = useState(false)

  const fail = (e: unknown) => {
    toast.add({
      title: e instanceof Error ? e.message : t('failed'),
      type: 'error',
    })
  }
  const gate = useStepUpGate(fail)

  if (error) return <p className="text-sm text-destructive">{t('loadError')}</p>
  if (!data) return null

  const send = async (path: HostActionPath, body: HostActionBody) => {
    const res = await postHostAction(path, body)
    setPreview(res.dry_run ? res : null)
    if (!res.dry_run) toast.add({ title: t('done'), type: 'success' })
    await queryClient.invalidateQueries({ queryKey: hostActionKeys.status })
  }
  const plan = (path: HostActionPath, body: HostActionBody) => {
    send(path, { ...body, dry_run: true }).catch(fail)
  }
  const confirmPending = () => {
    const p = pending
    if (!p) return
    setPending(null)
    void gate.guard(hostActionStepUp(p.path), () =>
      send(p.path, { ...p.body, confirm: p.word, dry_run: false }),
    )
  }
  const ask = (
    label: string,
    word: string,
    path: HostActionPath,
    body: HostActionBody = {},
  ) => (
    <Button
      variant="destructive"
      size="sm"
      onClick={() => setPending({ label, word, path, body })}
    >
      {label}
    </Button>
  )

  const dockerBody: HostActionBody = {
    live_restore: liveRestore ? true : undefined,
    nofile: nofile ? Number(nofile) : undefined,
  }

  return (
    <Card>
      <CardHeader className="pb-2">
        <CardTitle className="text-base">{t('title')}</CardTitle>
        <p className="text-sm text-muted-foreground">{t('description')}</p>
      </CardHeader>
      <CardContent className="space-y-4 text-sm">
        {!data.available ? (
          <p className="text-muted-foreground">
            {t('unavailable', { reason: data.reason })}
          </p>
        ) : (
          <>
            <section className="space-y-2">
              <h3 className="font-medium">{t('power.title')}</h3>
              {data.scheduled_power ? (
                <Alert variant="destructive">
                  <AlertDescription className="flex flex-wrap items-center gap-2">
                    {t(`power.scheduled.${data.scheduled_power.action}`, {
                      at: formatDateTime(data.scheduled_power.at),
                    })}
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => {
                        send('power/cancel', {}).catch(fail)
                      }}
                    >
                      {t('power.cancel')}
                    </Button>
                  </AlertDescription>
                </Alert>
              ) : (
                <div className="flex flex-wrap items-end gap-2">
                  <Label className="flex flex-col gap-1">
                    {t('power.delay')}
                    <Input
                      type="number"
                      min={1}
                      max={1440}
                      className="w-24"
                      value={delay}
                      onChange={(e) => setDelay(e.target.value)}
                    />
                  </Label>
                  {ask(t('power.reboot'), 'REBOOT', 'power', {
                    action: 'reboot',
                    delay_minutes: Number(delay),
                    skip_backup: skipBackup || undefined,
                  })}
                  {ask(t('power.shutdown'), 'SHUTDOWN', 'power', {
                    action: 'shutdown',
                    delay_minutes: Number(delay),
                  })}
                  <Label className="flex items-center gap-2">
                    <input
                      type="checkbox"
                      checked={skipBackup}
                      onChange={(e) => setSkipBackup(e.target.checked)}
                    />
                    {t('power.skipBackup')}
                  </Label>
                </div>
              )}
            </section>

            <section className="space-y-2">
              <h3 className="font-medium">{t('ssh.title')}</h3>
              {data.ssh.pending_confirm ? (
                <Alert variant="destructive">
                  <AlertDescription className="space-y-2">
                    <p>{t('ssh.pending')}</p>
                    <div className="flex flex-wrap gap-2">
                      {ask(t('ssh.keep'), 'KEEP', 'ssh/confirm')}
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => {
                          send('ssh/rollback', {}).catch(fail)
                        }}
                      >
                        {t('ssh.undo')}
                      </Button>
                    </div>
                  </AlertDescription>
                </Alert>
              ) : data.ssh.applied ? (
                <div className="flex flex-wrap items-center gap-2">
                  <span>{t('ssh.applied')}</span>
                  {ask(t('ssh.undo'), 'REVERT', 'ssh/rollback')}
                </div>
              ) : (
                <div className="flex flex-wrap gap-2">
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => plan('ssh', {})}
                  >
                    {t('preview')}
                  </Button>
                  {preview?.ssh
                    ? ask(t('ssh.apply'), 'HARDEN', 'ssh', {
                        plan_hash: preview.ssh.plan_hash,
                      })
                    : null}
                </div>
              )}
              {preview?.ssh ? (
                <div className="space-y-1">
                  <CodeBlock
                    code={preview.ssh.lines.join('\n')}
                    language="bash"
                    label={t('ssh.title')}
                  />
                  <p className="text-muted-foreground">
                    {t('ssh.keys', {
                      accounts: preview.ssh.key_accounts.join(', '),
                    })}
                  </p>
                </div>
              ) : null}
            </section>

            <section className="space-y-2">
              <h3 className="font-medium">{t('docker.title')}</h3>
              <div className="flex flex-wrap items-end gap-3">
                <Label className="flex items-center gap-2">
                  <input
                    type="checkbox"
                    checked={liveRestore}
                    onChange={(e) => setLiveRestore(e.target.checked)}
                  />
                  {t('docker.liveRestore')}
                </Label>
                <Label className="flex flex-col gap-1">
                  {t('docker.nofile')}
                  <Input
                    type="number"
                    min={1024}
                    className="w-32"
                    value={nofile}
                    onChange={(e) => setNofile(e.target.value)}
                  />
                </Label>
                <Button
                  size="sm"
                  variant="outline"
                  disabled={!liveRestore && !nofile}
                  onClick={() => plan('docker', dockerBody)}
                >
                  {t('preview')}
                </Button>
                {preview?.docker
                  ? ask(t('docker.apply'), 'APPLY', 'docker', {
                      ...dockerBody,
                      plan_hash: preview.docker.plan_hash,
                    })
                  : null}
                {data.docker.can_revert
                  ? ask(t('docker.revert'), 'REVERT', 'docker/revert')
                  : null}
              </div>
              {preview?.docker ? (
                <div className="space-y-1">
                  <CodeBlock
                    code={preview.docker.after}
                    language="json"
                    label={t('docker.configFile')}
                  />
                  {preview.docker.restart_needed ? (
                    <p className="text-muted-foreground">
                      {t('docker.restartNeeded')}
                    </p>
                  ) : null}
                </div>
              ) : null}
            </section>
          </>
        )}
      </CardContent>
      <ConfirmDialog
        open={pending !== null}
        onOpenChange={(open) => {
          if (!open) setPending(null)
        }}
        title={pending?.label ?? ''}
        description={t('confirmBody')}
        confirmLabel={pending?.label ?? ''}
        requireTyped={pending?.word}
        tone="destructive"
        onConfirm={confirmPending}
      />
      <StepUpDialog
        scope={gate.pending?.scope ?? null}
        description={t('stepUp')}
        onVerified={() => {
          void gate.onVerified()
        }}
        onCancel={gate.cancel}
      />
    </Card>
  )
}

// ref: 0561e47cca5d
