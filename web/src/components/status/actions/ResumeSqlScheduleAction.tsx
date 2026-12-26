import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useSwitchSqlSchedule } from '@/queries/sqlSchedules'
import { ActionError } from './shared'
import type { FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function ResumeSqlScheduleAction({ feed }: FixActionProps) {
  const database = feed.params?.database
  const id = feed.params?.schedule_id
  // A change with an unknown result needs its data checked first, in the console.
  if (!database || !id || feed.params?.reason === 'unsure') return null
  return <Resume database={database} id={id} />
}

function Resume({ database, id }: { database: string; id: string }) {
  const { t } = useTranslation('statusFix')
  const resume = useSwitchSqlSchedule(database)
  const refresh = useRefreshFeed()
  return (
    <>
      <Button
        size="sm"
        disabled={resume.isPending || resume.isSuccess}
        aria-label={t('sqlSchedule.label', { name: database })}
        onClick={() => {
          resume.mutate({ id, on: true }, { onSuccess: refresh })
        }}
      >
        {t('sqlSchedule.button')}
      </Button>
      <ActionError error={resume.error} />
    </>
  )
}

// ref: 63326d587ac2
