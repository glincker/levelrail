import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import {
  PinGlassIcon,
  RotateCcwGlassIcon,
  ScrollGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { toast } from '@/components/ui/toast'
import { LoadError } from '@/components/LoadError'
import { useRollbackToDeploy } from '../../queries/deployControl'
import {
  functionControlKeys,
  useFunctionVersions,
  type FunctionVersion,
} from '../../queries/functionControls'
import { usePublishLockActions } from '../../queries/publishLock'
import { RelativeTime } from '../kit'
import { TruncatedText } from '@/components/ui/TruncatedText'

function versionLabel(v: FunctionVersion): string {
  return v.commit_sha ? v.commit_sha.slice(0, 7) : v.image
}

export function FunctionVersionsTab({ name }: Readonly<{ name: string }>) {
  const { t } = useTranslation('functions')
  const { t: th } = useTranslation('functionHistory')
  const [asking, setAsking] = useState<{
    version: FunctionVersion
    pin: boolean
  } | null>(null)
  const qc = useQueryClient()
  const {
    data: versions,
    isPending,
    error,
    refetch,
  } = useFunctionVersions(name)
  const rollback = useRollbackToDeploy(name)
  const { rollbackAndLock } = usePublishLockActions(name)
  const busy = rollback.isPending || rollbackAndLock.isPending

  const done = () => {
    setAsking(null)
    void qc.invalidateQueries({ queryKey: functionControlKeys.versions(name) })
    toast.add({ title: t('detail.versions.done'), type: 'success' })
  }
  const failed = (e: Error) =>
    toast.add({
      title: t('detail.versions.failed'),
      description: e.message,
      type: 'error',
    })

  const confirm = () => {
    if (!asking) return
    const id = asking.version.deploy_id
    const handlers = { onSuccess: done, onError: failed }
    if (asking.pin) rollbackAndLock.mutate(id, handlers)
    else rollback.mutate({ deployId: id, confirm: true }, handlers)
  }
  const askValues = {
    name,
    version: asking ? versionLabel(asking.version) : '',
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('detail.versions.title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        <p className="text-sm text-muted-foreground">
          {t('detail.versions.help')}
        </p>
        {isPending ? (
          <div className="h-16 animate-pulse motion-reduce:animate-none rounded-md bg-muted" />
        ) : null}
        {error && !versions ? (
          <LoadError error={error} onRetry={() => void refetch()} />
        ) : null}
        {versions?.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {t('detail.versions.empty')}
          </p>
        ) : null}
        <ul className="divide-y divide-border">
          {versions?.map((v) => (
            <li
              key={v.deploy_id}
              className="flex flex-wrap items-center justify-between gap-3 py-2"
            >
              <div className="min-w-0 space-y-0.5">
                <p className="flex items-center gap-2 text-sm font-medium">
                  <TruncatedText
                    as="span"
                    text={versionLabel(v)}
                    className="truncate"
                  />
                  {v.live ? <Badge>{t('detail.versions.live')}</Badge> : null}
                  {v.status === 'succeeded' ? null : (
                    <Badge variant="muted">{v.status}</Badge>
                  )}
                </p>
                <p className="text-xs text-muted-foreground">
                  <RelativeTime at={v.started_at} />
                </p>
              </div>
              <div className="flex flex-wrap gap-2">
                <Button
                  size="sm"
                  variant="ghost"
                  nativeButton={false}
                  render={
                    <Link
                      to="/apps/$name/deploys/$deployId/logs"
                      params={{ name, deployId: v.deploy_id }}
                      aria-label={th('versions.logLabel', {
                        version: versionLabel(v),
                      })}
                    />
                  }
                >
                  <ScrollGlassIcon size="1.4em" aria-hidden />
                  {th('versions.log')}
                </Button>
                {v.rollbackable ? (
                  <>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={busy}
                      onClick={() => setAsking({ version: v, pin: false })}
                    >
                      <RotateCcwGlassIcon size="1.4em" aria-hidden />
                      {t('detail.versions.rollback')}
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={busy}
                      onClick={() => setAsking({ version: v, pin: true })}
                    >
                      <PinGlassIcon size="1.4em" aria-hidden />
                      {t('detail.versions.pin')}
                    </Button>
                  </>
                ) : null}
              </div>
            </li>
          ))}
        </ul>
        <ConfirmDialog
          open={asking !== null}
          onOpenChange={(open) => {
            if (!open) setAsking(null)
          }}
          title={th(
            asking?.pin ? 'versions.pinTitle' : 'versions.rollbackTitle',
            askValues,
          )}
          description={th(
            asking?.pin ? 'versions.pinBody' : 'versions.rollbackBody',
          )}
          confirmLabel={t(
            asking?.pin ? 'detail.versions.pin' : 'detail.versions.rollback',
          )}
          pending={busy}
          onConfirm={confirm}
        />
      </CardContent>
    </Card>
  )
}
