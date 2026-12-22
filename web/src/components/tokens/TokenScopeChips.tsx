import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { projectListQueryOptions } from '../../queries/projects'
import { teamListQueryOptions } from '../../queries/teams'
import type { TokenResource } from '../../types/token'
import { TruncatedText } from '@/components/ui/TruncatedText'

// Chips for the team and project a token is pinned to; an id stands in until names load.
export function TokenScopeChips({ scope }: { scope: TokenResource['scope'] }) {
  const { t } = useTranslation('settings')
  const platform = scope?.team_id === 'system'
  const teams = useQuery({
    ...teamListQueryOptions(),
    enabled: !!scope && !platform,
  })
  const projects = useQuery({
    ...projectListQueryOptions(),
    enabled: !!scope?.project_id,
  })
  if (!scope) return null
  if (platform) {
    return <Badge variant="outline">{t('tokens.scopeChip.platform')}</Badge>
  }
  const team = teams.data?.find((x) => x.id === scope.team_id)?.name
  const project = projects.data?.find((x) => x.id === scope.project_id)?.name
  return (
    <>
      <Badge variant="outline" className="max-w-full">
        <TruncatedText
          as="span"
          text={t('tokens.scopeChip.team', { name: team ?? scope.team_id })}
          className="truncate"
        />
      </Badge>
      {scope.project_id ? (
        <Badge variant="outline" className="max-w-full">
          <TruncatedText
            as="span"
            text={t('tokens.scopeChip.project', {
              name: project ?? scope.project_id,
            })}
            className="truncate"
          />
        </Badge>
      ) : null}
    </>
  )
}

// ref: 5db96ff62a38
