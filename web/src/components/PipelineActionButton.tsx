import type { ComponentProps } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import type { ActionState } from '../lib/pipelineRunActions'

// A refused action stays visible and says why: the wrapper takes focus and
// hover because a disabled button receives neither.
export function PipelineActionButton({
  state,
  children,
  pending = false,
  ...props
}: { state: ActionState; pending?: boolean } & Omit<
  ComponentProps<typeof Button>,
  'disabled'
>) {
  const { t } = useTranslation('pipelines')
  if (state.enabled) {
    return (
      <Button {...props} disabled={pending}>
        {children}
      </Button>
    )
  }
  const why = state.reason ? t(`runView.why.${state.reason}`) : ''
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <span
            tabIndex={0}
            className="inline-flex rounded-md focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none"
          >
            <Button {...props} disabled>
              {children}
            </Button>
            <span className="sr-only">{why}</span>
          </span>
        }
      />
      <TooltipContent>{why}</TooltipContent>
    </Tooltip>
  )
}
