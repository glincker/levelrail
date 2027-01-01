import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ChartColumnGlassIcon } from '@thesvg/ui-react'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Button } from '@/components/ui/button'
import { ReliabilityReportView } from '../components/reliability/ReliabilityReportView'

const DEFAULT_DAYS = 30
const DAY_CHOICES = [7, DEFAULT_DAYS, 90] as const

export const Route = createFileRoute('/reliability')({
  validateSearch: (search: Record<string, unknown>): { days?: number } => {
    const days = DAY_CHOICES.find((d) => d === Number(search.days))
    return days && days !== DEFAULT_DAYS ? { days } : {}
  },
  component: ReliabilityPage,
})

function ReliabilityPage() {
  const { t } = useTranslation('reliability')
  const { days = DEFAULT_DAYS } = Route.useSearch()
  const navigate = Route.useNavigate()

  return (
    <div className="[print-color-adjust:exact]">
      <PageTemplate
        title={t('title')}
        description={t('description')}
        icon={<ChartColumnGlassIcon size="1.4em" />}
        actions={
          <div className="flex flex-wrap gap-1 print:hidden">
            {DAY_CHOICES.map((d) => (
              <Button
                key={d}
                size="sm"
                variant={days === d ? 'secondary' : 'ghost'}
                aria-pressed={days === d}
                onClick={() => void navigate({ search: { days: d } })}
              >
                {t('days', { count: d })}
              </Button>
            ))}
            <Button size="sm" variant="outline" onClick={() => window.print()}>
              {t('print')}
            </Button>
          </div>
        }
      >
        <ReliabilityReportView days={days} />
      </PageTemplate>
    </div>
  )
}

// ref: b4997f9a9bbb
