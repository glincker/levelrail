import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import type { PipelineCacheInfo, PipelineCacheState } from '../types/pipelines'

const VARIANT: Record<
  PipelineCacheState,
  'success' | 'info' | 'warning' | 'muted'
> = {
  hit: 'success',
  partial: 'info',
  miss: 'warning',
  unknown: 'muted',
}

// The tooltip carries the first miss cause, so a slow job explains itself.
export function PipelineCacheChip({ cache }: { cache: PipelineCacheInfo }) {
  const { t } = useTranslation('pipelines')
  const label =
    cache.state === 'partial'
      ? t('runView.cache.partial', {
          cached: cache.cached ?? 0,
          total: cache.vertices ?? 0,
        })
      : t(`runView.cache.${cache.state}`)
  const cause = [cache.miss_step, cache.miss_cause].filter(Boolean).join(': ')
  const tip = cause
    ? t('runView.cache.firstMiss', { cause })
    : t(`runView.cache.${cache.state}Tip`)
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Badge
            variant={VARIANT[cache.state]}
            tabIndex={0}
            className="focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none"
          >
            {label}
          </Badge>
        }
      />
      <TooltipContent>{tip}</TooltipContent>
    </Tooltip>
  )
}
