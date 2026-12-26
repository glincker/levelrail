import { useTranslation } from 'react-i18next'
import type { TeamResource } from '../../queries/teams'

export function TeamTabMeta({ team }: { team: TeamResource }) {
  const { t } = useTranslation('teams')
  return (
    <span className="text-xs text-muted-foreground">
      {t('page.memberCount', { count: team.member_count })}
    </span>
  )
}

// ref: 5f0c924e19e3
