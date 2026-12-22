import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { PageTemplate } from '../shell/PageTemplate'
import { DashboardDock } from './DashboardDock'
import { DashboardGreeting } from './DashboardGreeting'

export function DashboardHero({
  onCustomize,
  children,
}: {
  /** Set while the Start cards are on screen, so they can be rearranged. */
  onCustomize?: () => void
  children: ReactNode
}) {
  const { t: td } = useTranslation('dashboard')

  return (
    <PageTemplate
      width="wide"
      title={td('hero.title')}
      banner={
        <DashboardGreeting
          actions={<DashboardDock onCustomize={onCustomize} />}
        />
      }
    >
      {children}
    </PageTemplate>
  )
}
