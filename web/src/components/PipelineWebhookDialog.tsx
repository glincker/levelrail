import { copyText } from '@/lib/clipboard'
import { useState, type Dispatch, type SetStateAction } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CopyGlassIcon,
  RefreshCwGlassIcon,
  TrashGlassIcon,
  WebhookGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { ModalHeader, ModalShell } from '@/components/ui/modal-shell'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import {
  useDeletePipelineWebhook,
  usePipelineWebhook,
  useRotatePipelineWebhook,
  useSetPipelineWebhook,
} from '../queries/pipelineExtras'
import type { Pipeline, PipelineWebhook } from '../types/pipelines'
import { PipelineWebhookDeliveries } from './PipelineWebhookDeliveries'
import { formatDateTime } from '@/lib/formatDate'
import { serverUrl, useServerBase } from '../lib/serverAddress'

interface Minted {
  url: string
  secret?: string
}

function CopyField({ label, value }: { label: string; value: string }) {
  const { t } = useTranslation('pipelines')
  return (
    <div className="space-y-1">
      <Label>{label}</Label>
      <div className="flex items-center gap-2">
        <code className="min-w-0 flex-1 break-all rounded-md bg-muted p-2 text-xs">
          {value}
        </code>
        <Button
          size="icon-sm"
          variant="outline"
          aria-label={`${t('webhook.copy')}: ${label}`}
          onClick={() =>
            void copyText(value, undefined, { title: t('webhook.copied') })
          }
        >
          <CopyGlassIcon size="1.4em" aria-hidden="true" />
        </Button>
      </div>
    </div>
  )
}

function mintedFrom(res: PipelineWebhook, base: string): Minted | null {
  if (!res.token || !res.path) {
    return null
  }
  return { url: serverUrl(base, res.path), secret: res.secret }
}

function WebhookBody({
  appName,
  pipeline,
  minted,
  setMinted,
}: {
  appName: string
  pipeline: Pipeline
  minted: Minted | null
  setMinted: Dispatch<SetStateAction<Minted | null>>
}) {
  const { t } = useTranslation('pipelines')
  const { base } = useServerBase()
  const {
    data: hook,
    isLoading,
    error,
  } = usePipelineWebhook(appName, pipeline.name)
  const set = useSetPipelineWebhook(appName, pipeline.name)
  const rotate = useRotatePipelineWebhook(appName, pipeline.name)
  const del = useDeletePipelineWebhook(appName, pipeline.name)
  const [wantHmac, setWantHmac] = useState(false)
  const [confirming, setConfirming] = useState<'rotate' | 'delete' | null>(null)
  const fail = (e: Error) => toast.add({ title: e.message, type: 'error' })
  const accept = (res: PipelineWebhook) => {
    const m = mintedFrom(res, base)
    if (m || res.secret) {
      setMinted((prev) => m ?? (prev ? { ...prev, secret: res.secret } : null))
    }
  }

  if (isLoading) {
    return <Skeleton className="h-24 w-full" />
  }
  if (error || !hook) {
    return (
      <Alert variant="destructive">
        <AlertDescription>
          {t('webhook.updateFailed')}: {error?.message}
        </AlertDescription>
      </Alert>
    )
  }
  const hasTrigger = (pipeline.triggers ?? []).includes('webhook')
  return (
    <div className="space-y-4">
      {!hasTrigger ? (
        <Alert>
          <AlertDescription>{t('webhook.needsFile')}</AlertDescription>
        </Alert>
      ) : null}
      {minted ? (
        <Alert
          variant="warning"
          role="status"
          className="flex flex-col gap-3 p-3"
        >
          <p className="text-xs text-foreground">{t('webhook.shownOnce')}</p>
          <CopyField label={t('webhook.url')} value={minted.url} />
          {minted.secret ? (
            <CopyField label={t('webhook.secret')} value={minted.secret} />
          ) : null}
        </Alert>
      ) : null}
      {!hook.configured ? (
        <div className="space-y-3">
          <p className="text-sm text-muted-foreground">
            {t('webhook.notConfigured')}
          </p>
          <div className="flex items-start gap-2">
            <Switch
              id="webhook-hmac-new"
              checked={wantHmac}
              onCheckedChange={setWantHmac}
              aria-label={t('webhook.hmac')}
            />
            <div>
              <Label htmlFor="webhook-hmac-new">{t('webhook.hmac')}</Label>
              <p className="text-xs text-muted-foreground">
                {t('webhook.hmacHint')}
              </p>
            </div>
          </div>
          <Button
            disabled={set.isPending}
            onClick={() =>
              set.mutate(
                { hmac: wantHmac, enabled: true },
                { onSuccess: accept, onError: fail },
              )
            }
          >
            <WebhookGlassIcon size="1.4em" aria-hidden="true" />
            {t('webhook.enable')}
          </Button>
        </div>
      ) : (
        <div className="space-y-4">
          <div className="flex items-center justify-between gap-3">
            <Label htmlFor="webhook-enabled">{t('webhook.enabled')}</Label>
            <Switch
              id="webhook-enabled"
              checked={hook.enabled ?? false}
              disabled={set.isPending}
              onCheckedChange={(enabled) =>
                set.mutate({ enabled }, { onError: fail })
              }
            />
          </div>
          <div className="flex items-start justify-between gap-3">
            <div>
              <Label htmlFor="webhook-hmac">{t('webhook.hmac')}</Label>
              <p className="text-xs text-muted-foreground">
                {t('webhook.hmacHint')}
              </p>
            </div>
            <Switch
              id="webhook-hmac"
              checked={hook.hmac ?? false}
              disabled={set.isPending}
              onCheckedChange={(hmac) =>
                set.mutate({ hmac }, { onSuccess: accept, onError: fail })
              }
            />
          </div>
          {!minted && hook.path ? (
            <CopyField
              label={t('webhook.url')}
              value={serverUrl(base, hook.path)}
            />
          ) : null}
          <p className="text-xs text-muted-foreground">
            {t('webhook.lastUsed', {
              when: hook.last_used_at
                ? formatDateTime(new Date(hook.last_used_at))
                : t('webhook.never'),
            })}
          </p>
          <div className="flex flex-wrap gap-2">
            <Button
              variant="outline"
              size="sm"
              disabled={rotate.isPending}
              onClick={() => setConfirming('rotate')}
            >
              <RefreshCwGlassIcon size="1.4em" aria-hidden="true" />
              {t('webhook.rotate')}
            </Button>
            <Button
              variant="destructive"
              size="sm"
              disabled={del.isPending}
              onClick={() => setConfirming('delete')}
            >
              <TrashGlassIcon size="1.4em" aria-hidden="true" />
              {t('webhook.delete')}
            </Button>
          </div>
          <p className="text-xs text-muted-foreground">
            {t('webhook.rotateHint')}
          </p>
          <PipelineWebhookDeliveries app={appName} name={pipeline.name} />
          <ConfirmDialog
            open={confirming !== null}
            onOpenChange={(open) => {
              if (!open) setConfirming(null)
            }}
            title={
              confirming === 'delete'
                ? t('webhook.deleteTitle')
                : t('webhook.rotateTitle')
            }
            description={t('webhook.breaksCallers')}
            confirmLabel={
              confirming === 'delete'
                ? t('webhook.delete')
                : t('webhook.rotate')
            }
            tone="destructive"
            onConfirm={() => {
              if (confirming === 'rotate') {
                rotate.mutate(undefined, { onSuccess: accept, onError: fail })
              } else {
                del.mutate(undefined, {
                  onSuccess: () => setMinted(null),
                  onError: fail,
                })
              }
              setConfirming(null)
            }}
          />
        </div>
      )}
    </div>
  )
}

export function PipelineWebhookDialog({
  appName,
  pipeline,
}: {
  appName: string
  pipeline: Pipeline
}) {
  const { t } = useTranslation('pipelines')
  const [open, setOpen] = useState(false)
  // Lives here so the shell knows a one-time value is on screen.
  const [minted, setMinted] = useState<Minted | null>(null)
  return (
    <ModalShell
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (!next) setMinted(null)
      }}
      keepOpenOnOutsidePress={minted !== null}
      size="md"
      trigger={
        <DialogTrigger render={<Button variant="outline" size="sm" />}>
          <WebhookGlassIcon size="1.4em" aria-hidden="true" />
          {t('webhook.button')}
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>
            {t('webhook.title', { name: pipeline.name })}
          </DialogTitle>
          <DialogDescription>{t('webhook.description')}</DialogDescription>
        </ModalHeader>
        {open ? (
          <WebhookBody
            appName={appName}
            pipeline={pipeline}
            minted={minted}
            setMinted={setMinted}
          />
        ) : null}
      </div>
    </ModalShell>
  )
}
