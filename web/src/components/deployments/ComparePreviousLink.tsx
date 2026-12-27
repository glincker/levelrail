import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { GitCompareGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { findLastGoodAttempt } from '../../lib/deployFailureSummary'
import { deployAttemptsQueryOptions } from '../../queries/deployAttempts'

/** Compares a deploy with the successful release before it; absent when none is known. */
export function ComparePreviousLink({
  appName,
  deployId,
}: Readonly<{ appName: string; deployId: string }>) {
  const { t } = useTranslation('deployEvents')
  const { data } = useQuery({
    ...deployAttemptsQueryOptions(appName),
    refetchInterval: false,
    retry: false,
  })
  const attempts = Array.isArray(data) ? data : []
  const current = attempts.find((a) => a.id === deployId)
  const previous = current && findLastGoodAttempt(attempts, current)
  if (!previous) return null
  return (
    <Button
      variant="outline"
      size="sm"
      className="self-start"
      nativeButton={false}
      render={
        <Link
          to="/apps/$name/deploys/compare"
          params={{ name: appName }}
          search={{ from: previous.id, to: deployId }}
        />
      }
    >
      <GitCompareGlassIcon size="1.4em" aria-hidden="true" />
      {t('comparePrevious')}
    </Button>
  )
}

// ref: e265f06cd6a1
