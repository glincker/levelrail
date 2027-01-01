import {
  CircleDashedGlassIcon,
  CirclePauseGlassIcon,
  CirclePlayGlassIcon,
  CircleStopGlassIcon,
  CircleXGlassIcon,
  ClockGlassIcon,
  CrownGlassIcon,
  FlaskConicalGlassIcon,
  GiftGlassIcon,
  LayoutTemplateGlassIcon,
  LinkGlassIcon,
  LoaderCircleGlassIcon,
  TrashGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import type { ComponentProps } from 'react'
import { StatusBadge } from '@/components/ui/status-badge'
import { isChangingState } from '../../queries/instabox'

type Look = {
  icon: UiIcon
  variant: ComponentProps<typeof StatusBadge>['variant']
}

const LOOKS = {
  beta: { icon: FlaskConicalGlassIcon, variant: 'accent' },
  planned: { icon: ClockGlassIcon, variant: 'muted' },
  template: { icon: LayoutTemplateGlassIcon, variant: 'accent' },
  unmanaged: { icon: LinkGlassIcon, variant: 'muted' },
  freePlan: { icon: GiftGlassIcon, variant: 'success' },
  paidPlan: { icon: CrownGlassIcon, variant: 'accent' },
} satisfies Record<string, Look>

const STATE_LOOKS = new Map<string, Look>([
  ['running', { icon: CirclePlayGlassIcon, variant: 'success' }],
  ['deleting', { icon: TrashGlassIcon, variant: 'accent' }],
  ['paused', { icon: CirclePauseGlassIcon, variant: 'warning' }],
  ['stopped', { icon: CircleStopGlassIcon, variant: 'muted' }],
  ['deleted', { icon: TrashGlassIcon, variant: 'muted' }],
  ['failed', { icon: CircleXGlassIcon, variant: 'destructive' }],
  ['error', { icon: CircleXGlassIcon, variant: 'destructive' }],
])

const CHANGING: Look = { icon: LoaderCircleGlassIcon, variant: 'accent' }

// A state the provider adds later still shows, with a neutral mark.
const UNKNOWN_STATE: Look = { icon: CircleDashedGlassIcon, variant: 'muted' }

/** One look per kind of badge on the sandbox pages. */
export function SandboxBadge({
  kind,
  label,
}: {
  kind: keyof typeof LOOKS
  label: string
}) {
  return <StatusBadge {...LOOKS[kind]} label={label} />
}

export function BoxStateBadge({ state }: { state: string }) {
  const other = isChangingState(state) ? CHANGING : UNKNOWN_STATE
  return <StatusBadge {...(STATE_LOOKS.get(state) ?? other)} label={state} />
}

export function PlanBadge({ tier, label }: { tier: string; label: string }) {
  return (
    <SandboxBadge
      kind={tier.toLowerCase() === 'free' ? 'freePlan' : 'paidPlan'}
      label={label}
    />
  )
}

// ref: 392815cf3fbd
