import { lazy, Suspense, useState, type ReactNode } from 'react'
import { PlusGlassIcon } from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Button } from '@/components/ui/button'
import { CARD_SURFACE } from '@/components/ui/card'
import { formatUsd } from '@/lib/assetsFormat'
import { formatDate } from '@/lib/formatDate'
import { cn } from '@/lib/utils'
import { useCanDeploy } from '../../hooks/useCanDeploy'
import {
  boxCapacity,
  useInstaboxBoxes,
  useInstaboxPlan,
  type InstaboxPlan,
} from '../../queries/instabox'

const NewBoxDialog = lazy(() => import('./NewBoxDialog'))

const MIB_PER_GIB = 1024

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="text-sm font-medium tabular-nums">{children}</dd>
    </div>
  )
}

/** The parts of a box size that InstaBox reported. */
function useBoxSize(plan: InstaboxPlan | undefined): string {
  const t = useUntypedNamespaceT('instabox')
  if (!plan) return ''
  const mem = plan.max_box_mem_mib
  return [
    plan.max_box_vcpus > 0
      ? t('plan.cpu', { value: plan.max_box_vcpus })
      : null,
    mem > 0
      ? t('plan.memory', {
          value:
            mem >= MIB_PER_GIB
              ? `${String(Number((mem / MIB_PER_GIB).toFixed(1)))} GiB`
              : `${String(mem)} MiB`,
        })
      : null,
    plan.max_box_disk_gib > 0
      ? t('plan.disk', { value: `${String(plan.max_box_disk_gib)} GiB` })
      : null,
  ]
    .filter((part) => part !== null)
    .join(', ')
}

/** What the plan allows, what is used, and a way to make an empty box. */
export function PlanBar({ account }: { account: string }) {
  const t = useUntypedNamespaceT('instabox')
  const canWrite = useCanDeploy()
  const list = useInstaboxBoxes(account)
  const { data: plan, isError, refetch } = useInstaboxPlan(account)
  const [creating, setCreating] = useState(false)
  const capacity = boxCapacity(plan, list.data)
  const size = useBoxSize(plan)
  const billed = plan && (plan.period_end !== '' || plan.cost_usd > 0)

  return (
    <section
      aria-label={t('plan.title')}
      className={cn(
        CARD_SURFACE,
        'flex flex-wrap items-center justify-between gap-x-8 gap-y-4 p-4',
      )}
    >
      <dl className="flex min-w-0 flex-wrap gap-x-8 gap-y-3">
        {capacity ? (
          <Fact label={t('plan.inUse')}>
            {t('usage', { used: capacity.used, limit: capacity.limit })}
          </Fact>
        ) : null}
        {size ? <Fact label={t('plan.size')}>{size}</Fact> : null}
        {billed ? (
          <Fact
            label={
              plan.period_end
                ? t('plan.spentUntil', { when: formatDate(plan.period_end) })
                : t('plan.spent')
            }
          >
            {formatUsd(plan.cost_usd)}
          </Fact>
        ) : null}
        {plan && plan.credits_usd > 0 ? (
          <Fact label={t('plan.credits')}>
            {t('plan.of', {
              value: formatUsd(plan.remaining_usd),
              total: formatUsd(plan.credits_usd),
            })}
          </Fact>
        ) : null}
        {plan && plan.starts_included > 0 ? (
          <Fact label={t('plan.starts')}>
            {t('plan.of', {
              value: plan.starts_used,
              total: plan.starts_included,
            })}
          </Fact>
        ) : null}
      </dl>
      <div className="flex flex-wrap items-center gap-3">
        {isError && !plan ? (
          <p role="status" className="text-sm text-muted-foreground">
            {t('plan.error')}{' '}
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => void refetch()}
            >
              {t('retry')}
            </Button>
          </p>
        ) : null}
        <Button
          type="button"
          size="sm"
          disabled={
            !canWrite ||
            capacity === null ||
            capacity.full ||
            plan?.card_required === true
          }
          onClick={() => {
            setCreating(true)
          }}
        >
          <PlusGlassIcon aria-hidden="true" />
          {t('newBox.open')}
        </Button>
      </div>
      <Suspense fallback={null}>
        {creating ? (
          <NewBoxDialog
            account={account}
            onClose={() => {
              setCreating(false)
            }}
          />
        ) : null}
      </Suspense>
    </section>
  )
}

// ref: 15adbb153c49
