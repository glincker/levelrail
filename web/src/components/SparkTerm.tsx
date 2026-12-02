import { useTranslation } from 'react-i18next'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'

// Plain-language label with the technical term in a tooltip.
export function SparkTerm({
  term,
  children,
}: {
  term: 'master' | 'memory' | 'driverLog' | 'retention'
  children: string
}) {
  const { t } = useTranslation('jobs')
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <span
            tabIndex={0}
            className="cursor-help underline decoration-dotted underline-offset-4"
          >
            {children}
          </span>
        }
      />
      <TooltipContent>{t(`spark.term.${term}`)}</TooltipContent>
    </Tooltip>
  )
}
