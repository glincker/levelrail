import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { InfoGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useVacationFreeze } from '../../queries/vacationFreeze'
import { ShellNotice } from './banners/ShellNotice'
import { formatDate } from '@/lib/formatDate'

// Shown on every page while the vacation freeze holds deploys and jobs.
export function VacationBanner() {
  const { t } = useTranslation('vacationFreeze', { useSuspense: false })
  const { data } = useVacationFreeze()
  if (!data?.active || !data.until) return null
  return (
    <ShellNotice
      kind="vacation"
      tone="warning"
      icon={<InfoGlassIcon />}
      text={t('active', {
        count: data.days_left,
        until: formatDate(new Date(data.until)),
      })}
      action={
        <Button
          size="sm"
          variant="outline"
          className="shrink-0"
          render={<Link to="/settings/deploy-policies" />}
        >
          {t('details')}
        </Button>
      }
    />
  )
}
