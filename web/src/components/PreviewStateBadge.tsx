import {
  BanGlassIcon,
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CirclePauseGlassIcon,
  ClockGlassIcon,
  HandGlassIcon,
  LoaderGlassIcon,
  MoonGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import type { VariantProps } from 'class-variance-authority'
import { useTranslation } from 'react-i18next'
import { Badge, type badgeVariants } from '@/components/ui/badge'
import { SpinIcon } from '@/components/ui/levelrail-loader'
import type { PreviewState } from '../lib/previewState'

const LOOK: Record<
  PreviewState,
  { variant: VariantProps<typeof badgeVariants>['variant']; icon: UiIcon }
> = {
  deploying: { variant: 'muted', icon: LoaderGlassIcon },
  active: { variant: 'success', icon: CircleCheckGlassIcon },
  running: { variant: 'success', icon: CircleCheckGlassIcon },
  not_running: { variant: 'warning', icon: CircleAlertGlassIcon },
  asleep: { variant: 'muted', icon: MoonGlassIcon },
  stopped: { variant: 'muted', icon: CirclePauseGlassIcon },
  expiring: { variant: 'warning', icon: ClockGlassIcon },
  removing: { variant: 'muted', icon: LoaderGlassIcon },
  removal_failed: { variant: 'destructive', icon: CircleAlertGlassIcon },
  failed: { variant: 'destructive', icon: CircleAlertGlassIcon },
  awaiting_approval: { variant: 'warning', icon: HandGlassIcon },
  limit_reached: { variant: 'muted', icon: BanGlassIcon },
}

/** The one state of a preview, the same on the app page and in the list of all previews. */
export function PreviewStateBadge({ state }: { state: PreviewState }) {
  const { t } = useTranslation('previews')
  const { variant, icon } = LOOK[state]
  const busy = state === 'deploying' || state === 'removing'
  return (
    <Badge variant={variant} className="rounded-full">
      <SpinIcon
        icon={icon}
        className={busy ? 'size-3.5 lr-spin' : 'size-3.5'}
        aria-hidden="true"
      />
      {t(`overview.status.${state}`)}
    </Badge>
  )
}

// ref: dcaa9b4a3e42
