import { useTranslation } from 'react-i18next'
import { ProgressRing } from '@/components/ui/progress-ring'
import { useMeQuickstart } from '../../queries/meQuickstart'
import { DockBubble } from './DockBubble'
import { QuickstartCard } from './QuickstartCard'

const FULL = 100

/** The first deploy checklist as a ring in the dock; it leaves once the required steps are done. */
export function QuickstartBubble() {
  const { t } = useTranslation('getStarted')
  const { data, isError } = useMeQuickstart()
  if (!data || isError || data.dismissed || data.done >= data.total) return null
  const progress = t('quickstart.progress', {
    done: data.done,
    total: data.total,
  })
  const left = data.steps
    .filter((s) => !s.done && !s.optional && !s.skipped)
    .map((s) => t(`quickstart.steps.${s.id}`))
  return (
    <DockBubble
      label={`${t('quickstart.title')}, ${progress}`}
      tip={[progress, left.join(', ')].filter(Boolean).join('. ')}
      motion="arc"
      title={false}
      icon={
        <span aria-hidden="true" className="contents">
          <ProgressRing
            value={(data.done / data.total) * FULL}
            label={progress}
            display={`${String(data.done)}/${String(data.total)}`}
            className="size-9 [&_svg]:size-9 [&>span]:text-[0.625rem] [&>span]:font-semibold"
          />
        </span>
      }
    >
      <QuickstartCard plain />
    </DockBubble>
  )
}

export default QuickstartBubble

// ref: f9361a506d30
