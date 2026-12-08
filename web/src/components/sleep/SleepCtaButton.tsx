import { Button } from '@/components/ui/button'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import type { SleepCta } from './useSleepCta'

export function SleepCtaButton({ cta }: Readonly<{ cta: SleepCta }>) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            type="button"
            size="sm"
            disabled={cta.pending || cta.disabled}
            aria-description={cta.hint}
            onClick={cta.run}
          />
        }
      >
        {cta.label}
      </TooltipTrigger>
      <TooltipContent>{cta.hint}</TooltipContent>
    </Tooltip>
  )
}

// ref: 69612f129277
