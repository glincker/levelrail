import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { HealthBadge } from '../health/HealthBadge'
import { followedAppsQueryOptions } from '../../queries/appFollows'

export function FollowedAppsCard() {
  const { t } = useTranslation('dashboard')
  const { data } = useQuery(followedAppsQueryOptions())
  if (!data?.apps.length) return null
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('follow.title')}</CardTitle>
      </CardHeader>
      <CardContent>
        <ul className="flex flex-wrap gap-3">
          {data.apps.map((name) => (
            <li
              key={name}
              className="flex items-center gap-2 rounded-lg border border-border px-3 py-2"
            >
              <Link
                to="/apps/$name"
                params={{ name }}
                className="font-medium hover:underline"
              >
                {name}
              </Link>
              <HealthBadge name={name} detailed={false} />
            </li>
          ))}
        </ul>
      </CardContent>
    </Card>
  )
}

// ref: 54d3756e23c3
