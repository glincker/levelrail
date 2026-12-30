import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { useIsRoot } from '../../hooks/useIsRoot'
import { aiControlQueryOptions } from '../../queries/aiControl'
import type { AgentPreset } from '../../lib/agentConfig'
import { RevokeAgentTokensDialog } from '../RevokeAgentTokensDialog'

/** Says what AI control will do with this agent's requests, with the off switches beside it. */
export function AgentAccessNotice({
  preset,
  onlyRefused = false,
}: Readonly<{ preset: AgentPreset['id']; onlyRefused?: boolean }>) {
  const { t } = useTranslation('settings', { useSuspense: false })
  const isRoot = useIsRoot()
  const { data } = useQuery({ ...aiControlQueryOptions(), retry: false })
  if (!data || (onlyRefused && data.mode !== 'off')) return null
  const refused = data.mode === 'off'
  const limited = data.mode === 'observe' && preset !== 'observer'
  return (
    <Alert variant={refused || limited ? 'warning' : 'default'}>
      <AlertDescription className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <span className="min-w-0 flex-1">
          <span className="font-medium text-foreground">
            {t('agentsPage.access.level', {
              level: t(`aiControl.modes.${data.mode}.label`),
            })}
          </span>{' '}
          {refused
            ? t('agentsPage.access.off')
            : limited
              ? t('agentsPage.access.observeOnly')
              : t(`aiControl.modes.${data.mode}.description`)}
        </span>
        <Link
          to="/settings/ai-control"
          className="text-sm underline underline-offset-4"
        >
          {t('agentsPage.access.change')}
        </Link>
        {isRoot ? (
          <RevokeAgentTokensDialog disabled={data.agent_token_count === 0} />
        ) : null}
      </AlertDescription>
    </Alert>
  )
}

// ref: 5310c97f19be
