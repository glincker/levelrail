import { useId, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon } from '@thesvg/ui-react'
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
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '../../hooks/useIsRoot'
import { ApiError } from '../../lib/apiError'
import { appKeys, fetchApps } from '../../queries/apps'
import {
  DEFAULT_APP_NOT_APPLIED,
  useDefaultApp,
  useSwitchDefaultApp,
  type DefaultApp,
} from '../../queries/defaultApp'
import { useRuntimeSettings } from '../../queries/runtimeSettings'

function stateOf(d: DefaultApp) {
  if (d.app === '') return { key: 'off', variant: 'muted' } as const
  if (!d.verified) return { key: 'waiting', variant: 'warning' } as const
  if (d.routed) return { key: 'routed', variant: 'success' } as const
  return { key: 'notRouted', variant: 'destructive' } as const
}

function RoutedDetails({ data }: { data: DefaultApp }) {
  const { t } = useTranslation('ipAccess')
  return (
    <div className="space-y-2 text-sm">
      {data.reason ? (
        <p className="text-muted-foreground">
          {t('defaultApp.reason', { reason: data.reason })}
        </p>
      ) : null}
      {data.urls.length > 0 ? (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <span className="font-medium text-foreground">
            {t('defaultApp.urls')}
          </span>
          {data.urls.map((url) => (
            <a
              key={url}
              href={url}
              target="_blank"
              rel="noreferrer"
              className="rounded font-mono text-xs underline underline-offset-2 focus-visible:ring-2 focus-visible:ring-ring"
            >
              {url}
            </a>
          ))}
        </div>
      ) : null}
      {data.routed && !data.plain_http ? (
        <p className="text-muted-foreground">{t('defaultApp.httpsOnly')}</p>
      ) : null}
      {data.notes.length > 0 ? (
        <ul className="list-disc space-y-1 pl-5 text-xs text-muted-foreground">
          {data.notes.map((note) => (
            <li key={note}>{note}</li>
          ))}
        </ul>
      ) : null}
    </div>
  )
}

export function DefaultAppCard() {
  const { t } = useTranslation('ipAccess')
  const selectId = useId()
  const isRoot = useIsRoot()
  const { data, error } = useDefaultApp()
  const { data: apps } = useQuery({
    queryKey: appKeys.list(),
    queryFn: () => fetchApps(),
  })
  const { data: runtime } = useRuntimeSettings()
  const change = useSwitchDefaultApp()
  const [draft, setDraft] = useState<string | null>(null)
  const [confirming, setConfirming] = useState(false)

  const names = (apps ?? []).map((a) => a.name)
  const current = data?.app ?? ''
  if (current && !names.includes(current)) names.push(current)
  const chosen =
    draft ?? (current || (names.length === 1 ? (names[0] ?? '') : ''))
  const ipMode = String(
    runtime?.settings.find((s) => s.key === 'ingress.ip_hosting')?.value ??
      'off',
  )
  const ipOn = ipMode !== 'off'
  const state = data ? stateOf(data) : null

  function apply(app: string | null) {
    change.mutate(app, {
      onSuccess: () => {
        setDraft(null)
        toast.add({
          type: 'success',
          title:
            app === null
              ? t('defaultApp.cleared')
              : t('defaultApp.saved', { app }),
        })
      },
      onSettled: () => {
        setConfirming(false)
      },
    })
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex flex-wrap items-center gap-2">
          <GlobeGlassIcon className="size-5" aria-hidden="true" />
          {t('defaultApp.title')}
          {state ? (
            <Badge variant={state.variant}>
              {t(`defaultApp.state.${state.key}`)}
            </Badge>
          ) : null}
        </CardTitle>
        <CardDescription>{t('defaultApp.description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        {error ? (
          <p className="text-sm text-muted-foreground">
            {t('defaultApp.loadFailed', { message: error.message })}
          </p>
        ) : null}
        {data ? (
          <>
            <div className="flex flex-wrap items-center gap-2">
              <Label htmlFor={selectId}>{t('defaultApp.app')}</Label>
              <NativeSelect
                id={selectId}
                className="min-w-48"
                value={chosen}
                disabled={!isRoot || ipOn || change.isPending}
                onChange={(e) => {
                  setDraft(e.target.value)
                }}
              >
                <option value="">{t('defaultApp.choose')}</option>
                {names.map((name) => (
                  <option key={name} value={name}>
                    {name}
                  </option>
                ))}
              </NativeSelect>
              <Button
                type="button"
                size="sm"
                disabled={
                  !isRoot ||
                  ipOn ||
                  change.isPending ||
                  chosen === '' ||
                  (chosen === current && data.routed)
                }
                onClick={() => {
                  change.reset()
                  setConfirming(true)
                }}
              >
                {t('defaultApp.set')}
              </Button>
              {current ? (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={!isRoot || change.isPending}
                  onClick={() => {
                    apply(null)
                  }}
                >
                  {t('defaultApp.turnOff')}
                </Button>
              ) : null}
            </div>
            {ipOn ? (
              <p className="text-xs text-muted-foreground">
                {t('defaultApp.blockedByIp', { mode: ipMode })}
              </p>
            ) : null}
            {isRoot ? null : (
              <p className="text-xs text-muted-foreground">{t('rootOnly')}</p>
            )}
            {data.source === 'env' ? (
              <p className="text-xs text-muted-foreground">
                {t('defaultApp.fromEnv')}
              </p>
            ) : null}
            {change.error ? (
              <Alert variant="destructive">
                <AlertTitle>
                  {change.error instanceof ApiError &&
                  change.error.code === DEFAULT_APP_NOT_APPLIED
                    ? t('defaultApp.restored')
                    : t('defaultApp.failed')}
                </AlertTitle>
                <AlertDescription>{change.error.message}</AlertDescription>
              </Alert>
            ) : null}
            {current ? <RoutedDetails data={data} /> : null}
          </>
        ) : null}
      </CardContent>
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('defaultApp.confirm.title', { app: chosen })}
        description={t('defaultApp.confirm.body', { app: chosen })}
        consequences={[
          t('defaultApp.confirm.hosts'),
          t('defaultApp.confirm.cookie', { app: chosen }),
          t('defaultApp.confirm.wait'),
        ]}
        confirmLabel={t('defaultApp.confirm.action')}
        pendingLabel={t('defaultApp.confirm.pending')}
        tone="destructive"
        pending={change.isPending}
        onConfirm={() => {
          apply(chosen)
        }}
      />
    </Card>
  )
}

// ref: c9866da47c9c
