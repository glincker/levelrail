import type { ReactNode } from 'react'
import { InfoTip as KitInfoTip } from '@/components/kit/InfoTip'

/** InfoTip is an info icon that opens a keyboard-reachable popover for long help text. `label` names the button, so callers pass a translated string. */
export function InfoTip({
  label,
  children,
  side,
}: {
  label: string
  children: ReactNode
  side?: 'top' | 'right' | 'bottom' | 'left'
}) {
  return (
    <KitInfoTip label={label} side={side} compact>
      {children}
    </KitInfoTip>
  )
}
