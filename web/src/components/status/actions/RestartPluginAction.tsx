import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import { usePluginDiagnostics } from '@/queries/pluginDiagnostics'
import { useRestartPlugin } from '@/queries/plugins'
import { ActionError } from './shared'
import { useRefreshFeed } from './useRefreshFeed'
import type { FixActionProps } from './shared'

export function RestartPluginAction(props: FixActionProps) {
  return useAbilities().can('root') ? <RestartPlugin {...props} /> : null
}

function RestartPlugin({ feed }: FixActionProps) {
  const { t } = useTranslation('statusFix')
  const name = feed.params?.name ?? feed.subject
  const diagnostics = usePluginDiagnostics(name).data
  const restart = useRestartPlugin()
  const refresh = useRefreshFeed()
  const output =
    diagnostics?.output.slice(-3).join('\n') || diagnostics?.last_error
  return (
    <>
      {output ? (
        <pre className="w-full font-mono text-xs wrap-anywhere whitespace-pre-wrap text-muted-foreground">
          {output}
        </pre>
      ) : null}
      <Button
        size="sm"
        disabled={restart.isPending}
        aria-label={t('plugin.label', { name })}
        onClick={() => {
          restart.mutate(name, { onSuccess: refresh })
        }}
      >
        {t('plugin.button')}
      </Button>
      <ActionError error={restart.error} />
    </>
  )
}

// ref: a3a2830408fe
