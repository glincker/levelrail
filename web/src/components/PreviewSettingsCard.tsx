import { useState } from 'react'
import { Trans, useTranslation } from 'react-i18next'
import { CameraGlassIcon, TrashGlassIcon } from '@thesvg/ui-react'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { toast } from '@/components/ui/toast'
import { useUnsavedGuard } from '../hooks/useUnsavedGuard'
import { InfoTip, SkeletonLine } from './kit'
import { PreviewModeSelector } from './PreviewModeSelector'
import { formatBytes } from '../lib/format'
import type { PreviewMode, PreviewStatus } from '../types/preview'
import {
  useCapturePreview,
  usePreviewStatus,
  usePrunePreview,
  useRefreshWhenCaptureEnds,
  useSetPreview,
} from '../queries/preview'
import { ClipReveal } from '@/components/ui/ClipReveal'

function storageText(bytes: number): string {
  return bytes > 0 ? formatBytes(bytes) : '0 B'
}

// PreviewSettingsCard picks a per-app deploy preview mode (GET/PUT
// /api/v1/apps/{name}/preview): off, metadata (one small request, no browser)
// or screenshot (a short-lived browser container per deploy).
export function PreviewSettingsCard({ appName }: { appName: string }) {
  const { t } = useTranslation('previews')
  const status = usePreviewStatus(appName)

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <CameraGlassIcon className="size-5 text-muted-foreground" />
          {t('settings.title')}
          <InfoTip label={t('settings.aboutLabel')}>
            {t('settings.about')}
          </InfoTip>
        </CardTitle>
        <CardDescription>{t('settings.description')}</CardDescription>
      </CardHeader>
      <CardContent>
        {status.isPending ? (
          <div className="space-y-2" aria-label={t('settings.loading')}>
            <SkeletonLine width="60%" />
            <SkeletonLine width="40%" />
          </div>
        ) : status.isError ? (
          <p className="text-sm text-muted-foreground">
            {t('settings.unavailable')}
          </p>
        ) : (
          <PreviewSettingsForm
            key={`${status.data.path}:${status.data.wait_ms}`}
            appName={appName}
            status={status.data}
          />
        )}
      </CardContent>
    </Card>
  )
}

function PreviewSettingsForm({
  appName,
  status,
}: {
  appName: string
  status: PreviewStatus
}) {
  const { t } = useTranslation('previews')
  const setPreview = useSetPreview(appName)
  const capture = useCapturePreview(appName)
  const prune = usePrunePreview(appName)
  const [path, setPath] = useState(status.path)
  const [waitMs, setWaitMs] = useState(String(status.wait_ms))
  useRefreshWhenCaptureEnds(appName, status.capturing)

  const waitValue = Number(waitMs)
  const waitValid = Number.isInteger(waitValue) && waitValue >= 0
  const dirty = path !== status.path || waitValue !== status.wait_ms
  const capturing = status.capturing || capture.isPending
  const guard = useUnsavedGuard(dirty)

  function onError(title: string) {
    return (error: Error) =>
      toast.add({ title, description: error.message, type: 'error' })
  }

  function changeMode(next: PreviewMode) {
    setPreview.mutate(
      { mode: next },
      {
        onSuccess: () =>
          toast.add({
            title: t(
              next === 'off'
                ? 'settings.turnedOff'
                : next === 'metadata'
                  ? 'settings.setMetadata'
                  : 'settings.setScreenshot',
            ),
            type: 'success',
          }),
        onError: onError(t('settings.updateError')),
      },
    )
  }

  function save() {
    setPreview.mutate(
      { path, wait_ms: waitValue },
      {
        onSuccess: () =>
          toast.add({ title: t('settings.saved'), type: 'success' }),
        onError: onError(t('settings.saveError')),
      },
    )
  }

  function pruneNow() {
    prune.mutate(undefined, {
      onSuccess: (res) =>
        toast.add({
          title: t('settings.pruned'),
          description: t('settings.prunedDetail', {
            removed: res.removed,
            freed: storageText(res.freed_bytes),
          }),
          type: 'success',
        }),
      onError: onError(t('settings.pruneError')),
    })
  }

  return (
    <div className="space-y-4">
      {guard}
      {!status.server_enabled ? (
        <Banner variant="info" title={t('settings.offTitle')}>
          <Trans
            t={t}
            i18nKey="settings.offBody"
            components={{ code: <code className="font-mono text-xs" /> }}
          />
        </Banner>
      ) : null}

      <PreviewModeSelector
        value={status.mode}
        defaultMode={status.default_mode}
        disabled={setPreview.isPending}
        onChange={changeMode}
      />

      <div className="grid gap-4 sm:grid-cols-2">
        <div className="space-y-1.5">
          <Label htmlFor="preview-path" className="flex items-center gap-1.5">
            {t('settings.pathLabel')}
            <InfoTip label={t('settings.pathAboutLabel')}>
              {t('settings.pathAbout')}
            </InfoTip>
          </Label>
          <Input
            id="preview-path"
            value={path}
            onChange={(e) => setPath(e.target.value)}
            placeholder="/"
            spellCheck={false}
          />
        </div>
        {status.mode === 'screenshot' ? (
          <div className="space-y-1.5">
            <Label htmlFor="preview-wait" className="flex items-center gap-1.5">
              {t('settings.waitLabel')}
              <InfoTip label={t('settings.waitAboutLabel')}>
                {t('settings.waitAbout')}
              </InfoTip>
            </Label>
            <Input
              id="preview-wait"
              inputMode="numeric"
              value={waitMs}
              onChange={(e) => setWaitMs(e.target.value)}
              aria-invalid={!waitValid}
            />
          </div>
        ) : null}
      </div>
      <div>
        <Button
          size="sm"
          onClick={save}
          disabled={!dirty || !waitValid || setPreview.isPending}
        >
          {t('settings.save')}
        </Button>
      </div>

      <dl className="grid gap-x-6 gap-y-2 text-sm sm:grid-cols-2">
        <div>
          <dt className="text-muted-foreground">{t('settings.storageApp')}</dt>
          <dd className="font-medium text-foreground">
            {t('settings.storageAppValue', {
              size: storageText(status.storage.app_bytes),
              previews: status.storage.app_count,
            })}
          </dd>
        </div>
        <div>
          <dt className="text-muted-foreground">{t('settings.storageAll')}</dt>
          <dd className="font-medium text-foreground">
            {t('settings.storageAllValue', {
              size: storageText(status.storage.total_bytes),
              max: status.max_total_mb,
            })}
          </dd>
        </div>
        <div>
          <dt className="flex items-center gap-1.5 text-muted-foreground">
            {t('settings.retention')}
            <InfoTip label={t('settings.retentionAboutLabel')}>
              {t('settings.retentionAbout', {
                keep: status.keep_per_app,
                days: status.ttl_days,
                max: status.max_total_mb,
              })}
            </InfoTip>
          </dt>
          <dd className="font-medium text-foreground">
            {t('settings.retentionValue', {
              keep: status.keep_per_app,
              days: status.ttl_days,
            })}
          </dd>
        </div>
        {status.mode === 'screenshot' || status.browser_image ? (
          <div>
            <dt className="text-muted-foreground">
              {t('settings.browserImage')}
            </dt>
            <dd className="truncate font-mono text-xs text-foreground">
              <ClipReveal text={status.image} />
              {status.image}
            </dd>
          </div>
        ) : null}
      </dl>

      <div className="flex flex-wrap gap-2">
        <Button
          variant="outline"
          size="sm"
          onClick={() =>
            capture.mutate(undefined, {
              onError: onError(t('settings.captureError')),
            })
          }
          disabled={
            status.mode === 'off' || !status.server_enabled || capturing
          }
        >
          <CameraGlassIcon className="size-5" data-icon="inline-start" />
          {t(capturing ? 'settings.capturing' : 'settings.recapture')}
        </Button>
        <Button
          variant="outline"
          size="sm"
          onClick={pruneNow}
          disabled={prune.isPending}
        >
          <TrashGlassIcon className="size-5" data-icon="inline-start" />
          {t(prune.isPending ? 'settings.pruning' : 'settings.pruneNow')}
        </Button>
      </div>
    </div>
  )
}
