import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useIsRoot } from '../../hooks/useIsRoot'
import {
  useAgentRolloutControl,
  useNodeVersionSkew,
  useUpdateAgentAnyway,
  type AgentRollout,
  type RolloutAction,
} from '../../queries/nodeInsight'
import { useSetRuntimeSetting } from '../../queries/runtimeSettings'

function rolloutActions(state: AgentRollout['state']): RolloutAction[] {
  switch (state) {
    case 'staged':
    case 'resumed':
      return ['pause', 'abort']
    case 'paused':
      return ['resume', 'abort']
    case 'aborted':
      return ['resume']
    default:
      return []
  }
}

// Only appears when at least one agent is behind, so a current fleet stays quiet.
export function NodeVersionSkewCard() {
  const { t } = useTranslation('nodeSkew')
  const { t: to } = useTranslation('onboarding')
  const { data, refetch } = useNodeVersionSkew()
  const setSetting = useSetRuntimeSetting()
  const anyway = useUpdateAgentAnyway()
  const control = useAgentRolloutControl()
  const isRoot = useIsRoot()
  const [confirmStop, setConfirmStop] = useState(false)
  if (!data || data.behind === 0) return null

  return (
    <Card id="node-version-skew">
      <CardHeader>
        <CardTitle>
          {t('skew.title', {
            count: data.behind,
            version: data.control_plane_version,
          })}
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-2 text-sm">
        <p className="text-muted-foreground">{t('skew.description')}</p>
        <ol className="list-decimal space-y-1 pl-5">
          {data.plan.map((s) => (
            <li key={s.node_id}>
              <Link
                to="/nodes/$id"
                params={{ id: s.node_id }}
                className="font-medium underline-offset-2 hover:underline max-sm:inline-flex max-sm:min-h-8 max-sm:items-center"
              >
                {s.name}
              </Link>{' '}
              <span className="text-muted-foreground">
                {t('skew.step', { from: s.from || '?', to: s.to })}
                {s.note === 'cordoned' ? `, ${t('skew.notes.cordoned')}` : ''}
                {s.note === 'offline' ? `, ${t('skew.notes.offline')}` : ''}
              </span>{' '}
              <Button
                variant="link"
                size="sm"
                className="h-auto p-0 text-xs"
                disabled={anyway.isPending}
                onClick={() => anyway.mutate(s.node_id)}
              >
                {anyway.isSuccess && anyway.variables === s.node_id
                  ? t('skew.updateAnyway.queued')
                  : t('skew.updateAnyway.action')}
              </Button>
            </li>
          ))}
        </ol>
        <p className="text-xs text-muted-foreground">{t('skew.howTo')}</p>
        <p className="text-xs text-muted-foreground">
          {t('skew.updateAnyway.disclaimer')}
        </p>
        {data.rollout?.state && (
          <p className="text-xs text-muted-foreground">
            {t(`skew.rollout.${data.rollout.state}`, {
              wave: data.rollout.current_wave ?? 1,
              waves: data.rollout.waves ?? 2,
              done: data.rollout.on_target ?? 0,
              total: data.rollout.total ?? 0,
              reason: data.rollout.reason ?? '',
            })}
          </p>
        )}
        {isRoot && rolloutActions(data.rollout?.state).length > 0 && (
          <div className="flex flex-wrap gap-2">
            {rolloutActions(data.rollout?.state).map((action) => (
              <Button
                key={action}
                variant={action === 'abort' ? 'destructive' : 'outline'}
                size="sm"
                className="max-sm:min-h-11"
                disabled={control.isPending}
                onClick={() => {
                  if (action === 'abort') setConfirmStop(true)
                  else control.mutate(action)
                }}
              >
                {t(`skew.controls.${action}`)}
              </Button>
            ))}
          </div>
        )}
        {control.error && (
          <p role="alert" className="text-xs text-destructive">
            {control.error.message}
          </p>
        )}
        <ConfirmDialog
          open={confirmStop}
          onOpenChange={setConfirmStop}
          title={t('skew.controls.confirmTitle')}
          description={t('skew.controls.confirmDescription')}
          confirmLabel={t('skew.controls.abort')}
          tone="destructive"
          pending={control.isPending}
          onConfirm={() => {
            setConfirmStop(false)
            control.mutate('abort')
          }}
        />
        <p className="text-xs text-muted-foreground">
          {data.auto_update
            ? t('skew.autoUpdate.on')
            : t('skew.autoUpdate.off')}
        </p>
        {isRoot && !data.auto_update ? (
          <Button
            variant="outline"
            size="sm"
            className="max-sm:min-h-11"
            disabled={setSetting.isPending}
            onClick={() => {
              setSetting.mutate(
                { key: 'nodes.agent_auto_update', value: true },
                { onSuccess: () => void refetch() },
              )
            }}
          >
            {to('updates.turnOn')}
          </Button>
        ) : null}
        {setSetting.error && (
          <p role="alert" className="text-xs text-destructive">
            {setSetting.error.message}
          </p>
        )}
      </CardContent>
    </Card>
  )
}
