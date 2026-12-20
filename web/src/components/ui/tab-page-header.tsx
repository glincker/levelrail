import type { ReactNode } from 'react'
import { PageBanner } from '@/components/PageBanner'

export interface TabPageHeaderProps {
  title: string
  /** One line, about 12 words; longer copy belongs in a Learn more link. */
  description: string
  icon?: ReactNode
  /** Primary action first; it sits on the right of the row. */
  actions?: ReactNode
}

// Compact header shared by the Servers tab group so every tab shares one left edge and height.
export function TabPageHeader({
  title,
  description,
  icon,
  actions,
}: TabPageHeaderProps) {
  return (
    <PageBanner
      icon={icon}
      titleKey={title}
      titleText={title}
      descriptionKey={description}
      descriptionText={description}
      action={actions}
      size="compact"
    />
  )
}

// ref: 0674c78356cd
