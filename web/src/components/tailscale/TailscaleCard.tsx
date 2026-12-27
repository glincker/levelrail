import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { CodeBlock } from '@/components/ui/code-block'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { CopyButton } from '@/components/ui/copy-button'
import { toast } from '@/components/ui/toast'
import { HelpRow } from '../cloudflareTunnel/TunnelHelp'
import {
  useDisconnectTailscale,
  useUpdateTailscale,
  type TailscaleStatus,
} from '../../queries/tailscale'
import { ConnectForm } from './ConnectForm'
import { ServePanel } from './ServePanel'
import { healthState } from './healthState'
import { TailscaleHealth } from './TailscaleHealth'
import { tailscaleErrorText } from './tailscaleError'

// Problems a fresh key clears, so the key form opens by itself.
const KEY_PROBLEMS = ['bad_key', 'needs_login', 'bad_tags']

function HostCommands({ settings }: Readonly<{ settings: TailscaleStatus }>) {
  const { t } = useTranslation('tailscale')
  return (
    <ul className="space-y-3">
      {settings.host.guide.map((g) => (
        <li key={g.app ?? g.target} className="space-y-1">
          <p className="text-sm font-medium">
            {g.app ?? t('serve.dashboard')}
            {g.url ? (
              <span className="ml-2 font-normal break-all text-muted-foreground">
                {g.url}
              </span>
            ) : null}
          </p>
          <CodeBlock code={g.command} label={t('commands')} wrap />
          <p className="text-sm text-muted-foreground">
            {t('host.undo')} <code className="break-all">{g.undo}</code>{' '}
            <CopyButton value={g.undo} />
          </p>
        </li>
      ))}
    </ul>
  )
}

export function TailscaleCard({
  settings,
}: Readonly<{ settings: TailscaleStatus }>) {
  const { t } = useTranslation('tailscale')
  const update = useUpdateTailscale()
  const disconnect = useDisconnectTailscale()
  const state = healthState(settings)
  const stored = settings.key_saved || settings.enabled
  const problem = update.error ?? null

  return (
    <div className="space-y-4">
      <Card>
        <CardContent className="space-y-6">
          <TailscaleHealth
            settings={settings}
            busy={update.isPending}
            onTurnOn={() => update.mutate({ enabled: true })}
          />
          {problem ? (
            <p role="alert" className="text-sm text-tone-danger">
              {tailscaleErrorText(problem, t('form.masterKey'))}
            </p>
          ) : null}
          {state === 'off' ? <ConnectForm settings={settings} /> : null}
        </CardContent>
      </Card>

      {settings.enabled ? (
        <Card>
          <CardHeader>
            <CardTitle>{t('serve.title')}</CardTitle>
          </CardHeader>
          <CardContent>
            <ServePanel settings={settings} />
          </CardContent>
        </Card>
      ) : null}

      {state === 'host' ? (
        <Card>
          <CardHeader>
            <CardTitle>{t('host.title')}</CardTitle>
          </CardHeader>
          <CardContent className="space-y-3">
            <p className="text-sm text-muted-foreground">{t('host.note')}</p>
            <HostCommands settings={settings} />
          </CardContent>
        </Card>
      ) : null}

      {state === 'off' ? null : (
        <Card>
          <CardContent className="-my-2 divide-y divide-border">
            <HelpRow
              title={state === 'host' ? t('host.useKey') : t('form.title')}
              defaultOpen={KEY_PROBLEMS.includes(settings.problem ?? '')}
            >
              <ConnectForm settings={settings} />
            </HelpRow>
            {state !== 'host' && settings.host.guide.length > 0 ? (
              <HelpRow title={t('host.title')}>
                <p className="mb-3 text-sm text-muted-foreground">
                  {t('host.note')}
                </p>
                <HostCommands settings={settings} />
              </HelpRow>
            ) : null}
          </CardContent>
        </Card>
      )}

      {stored ? (
        <ConfirmAction
          title={t('disconnect.title')}
          consequences={[t('disconnect.stops'), t('disconnect.key')]}
          confirmLabel={t('disconnect.confirm')}
          pendingLabel={t('disconnect.pending')}
          pending={disconnect.isPending}
          error={
            disconnect.isError
              ? tailscaleErrorText(disconnect.error, t('form.masterKey'))
              : null
          }
          onOpenChange={() => disconnect.reset()}
          onConfirm={(close) =>
            disconnect.mutate(undefined, {
              onSuccess: () => {
                close()
                toast.add({ title: t('disconnect.done'), type: 'success' })
              },
            })
          }
          trigger={(openDialog) => (
            <Button type="button" variant="outline" onClick={openDialog}>
              {t('disconnect.confirm')}
            </Button>
          )}
        />
      ) : null}
    </div>
  )
}
