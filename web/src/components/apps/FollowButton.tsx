import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { BellGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import {
  appFollowQueryOptions,
  useSetAppFollow,
} from '../../queries/appFollows'

// Follow is per account, so it hides for callers without one (the query fails).
export function FollowButton({ app }: { app: string }) {
  const { t } = useTranslation('dashboard')
  const { data } = useQuery(appFollowQueryOptions(app))
  const set = useSetAppFollow(app)
  if (!data) return null
  return (
    <Button
      variant={data.following ? 'secondary' : 'outline'}
      size="sm"
      aria-pressed={data.following}
      disabled={set.isPending}
      onClick={() => {
        set.mutate(!data.following, {
          onSuccess: (res) => {
            if (res.following && !res.push_ready) {
              toast.add({ title: t('follow.enablePush'), type: 'info' })
            }
          },
          onError: (err) => toast.add({ title: err.message, type: 'error' }),
        })
      }}
    >
      <BellGlassIcon size="1.1em" />
      {data.following ? t('follow.following') : t('follow.follow')}
    </Button>
  )
}

// ref: 50136b1918ef
