import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Field, FieldLabel } from '@/components/ui/field'
import { NativeSelect } from '@/components/ui/native-select'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { hubStepUpMessage, useHubStepUp } from '../../hooks/useHubStepUp'
import { useAppListOptional } from '../../queries/apps'
import {
  useTailscaleServe,
  useTailscaleUnserve,
  type TailscaleServeInput,
  type TailscaleStatus,
} from '../../queries/tailscale'

const DASHBOARD = ''

type Visibility = 'tailnet' | 'public'

/** Lists what is served and adds one more; every public address needs a confirm and step-up. */
export function ServePanel({
  settings,
}: Readonly<{ settings: TailscaleStatus }>) {
  const { t } = useTranslation('tailscale')
  const { t: tHub } = useTranslation('cloudflareHub')
  const serve = useTailscaleServe()
  const unserve = useTailscaleUnserve()
  const apps = useAppListOptional().data ?? []
  const [picked, setPicked] = useState<string | null>(null)
  const [visibility, setVisibility] = useState<Visibility>('tailnet')
  const [confirming, setConfirming] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const stepUp = useHubStepUp('tailscale', (e) =>
    setError(hubStepUpMessage(e, tHub)),
  )

  const served = new Set(settings.serves.map((s) => s.app ?? DASHBOARD))
  const choices = [
    ...(settings.dashboard_blocked ? [] : [DASHBOARD]),
    ...apps.filter((a) => !a.node_id).map((a) => a.name),
  ]
  // Prefill the first thing not served yet, the dashboard first.
  const target =
    picked ?? choices.find((c) => !served.has(c)) ?? choices[0] ?? DASHBOARD
  const name = target === DASHBOARD ? t('serve.dashboard') : target

  function send() {
    setError(null)
    const input: TailscaleServeInput =
      target === DASHBOARD
        ? { target: 'dashboard' }
        : { target: 'app', app: target }
    if (visibility === 'public') {
      input.public = true
      input.confirm_public = true
    }
    void stepUp.run(async () => {
      await serve.mutateAsync(input)
      setVisibility('tailnet')
      setPicked(null)
    }, t('serve.stepUpReason'))
  }

  return (
    <div className="space-y-4">
      {settings.serves.length > 0 ? (
        <ul className="divide-y divide-border">
          {settings.serves.map((s) => {
            const label = s.app ?? t('serve.dashboard')
            return (
              <li key={s.app ?? DASHBOARD} className="space-y-1 py-2">
                <div className="flex flex-wrap items-center gap-2 text-sm">
                  <span className="font-medium">{label}</span>
                  <Badge variant={s.public ? 'warning' : 'muted'}>
                    {s.public ? t('serve.public') : t('serve.private')}
                  </Badge>
                  {s.url ? (
                    <a
                      href={s.url}
                      target="_blank"
                      rel="noreferrer"
                      className="min-w-0 break-all underline underline-offset-4"
                    >
                      {s.url}
                    </a>
                  ) : (
                    <span className="text-muted-foreground">
                      {t('serve.port', { port: s.port })}
                    </span>
                  )}
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    className="ml-auto"
                    aria-label={t('serve.stopNamed', { name: label })}
                    disabled={unserve.isPending}
                    onClick={() => {
                      setError(null)
                      unserve.mutate(s.app ?? DASHBOARD, {
                        onError: (e) => setError(e.message),
                      })
                    }}
                  >
                    {t('serve.stop')}
                  </Button>
                </div>
                {s.warnings?.map((w) => (
                  <p key={w} className="text-sm text-tone-warning">
                    {w}
                  </p>
                ))}
              </li>
            )
          })}
        </ul>
      ) : null}

      {choices.length > 0 ? (
        <div className="flex flex-wrap items-end gap-3">
          <Field className="w-auto min-w-48">
            <FieldLabel htmlFor="tailscale-target">
              {t('serve.what')}
            </FieldLabel>
            <NativeSelect
              id="tailscale-target"
              value={target}
              onChange={(e) => setPicked(e.target.value)}
            >
              {choices.map((c) => (
                <option key={c} value={c}>
                  {c === DASHBOARD ? t('serve.dashboard') : c}
                </option>
              ))}
            </NativeSelect>
          </Field>
          <SegmentedControl
            aria-label={t('serve.visibility')}
            value={visibility}
            onValueChange={setVisibility}
            options={[
              { value: 'tailnet', label: t('serve.private') },
              { value: 'public', label: t('serve.public') },
            ]}
          />
          <Button
            type="button"
            disabled={serve.isPending}
            onClick={() => {
              if (visibility === 'public') setConfirming(true)
              else send()
            }}
          >
            {t('serve.action')}
          </Button>
        </div>
      ) : null}
      {settings.dashboard_blocked ? (
        <p className="text-sm text-muted-foreground">
          {settings.dashboard_blocked}
        </p>
      ) : null}
      {error ? (
        <p role="alert" className="text-sm text-tone-danger">
          {error}
        </p>
      ) : null}

      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('funnel.title', { name })}
        consequences={[
          t('funnel.anyone'),
          target === DASHBOARD ? t('funnel.dashboard') : t('funnel.rules'),
        ]}
        confirmLabel={t('funnel.confirm')}
        onConfirm={() => {
          setConfirming(false)
          send()
        }}
      />
      {stepUp.dialog}
    </div>
  )
}
