import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import type { Domain } from '../../queries/domains'

const ReachDialog = lazy(() =>
  import('./ReachDialog').then((m) => ({ default: m.ReachDialog })),
)

/** ReachCell is the per-row mode chip; it opens the reason and override dialog. */
export function ReachCell({ domain }: { domain: Domain }) {
  const { t } = useTranslation('domainReach')
  const [open, setOpen] = useState(false)
  if (!domain.reach_mode) {
    return <span className="text-xs text-muted-foreground/60">-</span>
  }
  const reason = t(`reason.${domain.reach_reason ?? 'no_evidence'}`)
  return (
    <>
      <button
        type="button"
        className="rounded-full outline-none focus-visible:ring-2 focus-visible:ring-ring"
        title={reason}
        aria-label={t('open', {
          domain: domain.domain,
          mode: t(`mode.${domain.reach_mode}`),
        })}
        onClick={() => {
          setOpen(true)
        }}
      >
        <Badge
          variant={domain.reach_mode === 'undetermined' ? 'warning' : 'muted'}
        >
          {t(`mode.${domain.reach_mode}`)}
        </Badge>
      </button>
      {open ? (
        <Suspense fallback={null}>
          <ReachDialog
            domain={domain}
            onClose={() => {
              setOpen(false)
            }}
          />
        </Suspense>
      ) : null}
    </>
  )
}

// ref: 8f953e73e085
