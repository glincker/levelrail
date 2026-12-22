import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { DoctorCheckRow } from '../DoctorCheckRow'
import {
  runDoctorCheck,
  systemDoctorQueryOptions,
} from '../../queries/systemDoctor'

/** ServerCheckStep lists what the doctor wants fixed, with a timeout and retry instead of an endless spinner. */
export default function ServerCheckStep() {
  const { t } = useTranslation('onboarding')
  const doctor = useQuery({ ...systemDoctorQueryOptions(), retry: false })
  if (doctor.isPending) {
    return (
      <div role="status" className="space-y-2">
        <p className="text-sm text-muted-foreground">{t('server.checking')}</p>
        <Skeleton className="h-24 w-full" />
      </div>
    )
  }
  const bad = doctor.data?.checks.filter(
    (c) => c.status === 'fail' || c.status === 'warn',
  )
  return (
    <div className="space-y-3">
      {doctor.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {t('server.failed')}
        </p>
      ) : bad?.length === 0 ? (
        <p className="text-sm">{t('server.allGood')}</p>
      ) : null}
      <ul className="space-y-2">
        {bad?.map((check) => (
          <DoctorCheckRow
            key={check.code}
            check={check}
            onRecheck={
              check.check_id
                ? async () => {
                    await runDoctorCheck(check.check_id ?? '')
                    await doctor.refetch()
                  }
                : undefined
            }
          />
        ))}
      </ul>
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={doctor.isFetching}
        onClick={() => void doctor.refetch()}
      >
        {t('server.recheck')}
      </Button>
    </div>
  )
}

// ref: 9742fa762a55
