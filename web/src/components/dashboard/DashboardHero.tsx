import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { PageTemplate } from '../shell/PageTemplate'
import { DashboardDock } from './DashboardDock'
import { DashboardGreeting } from './DashboardGreeting'

export function DashboardHero({
  onCustomize,
  firstRun = false,
  children,
}: {
  /** Set while the Start cards are on screen, so they can be rearranged. */
  onCustomize?: () => void
  /** No app exists yet: the greeting says so and the page shows the setup cards in full. */
  firstRun?: boolean
  children: ReactNode
}) {
  const { t: td } = useTranslation('dashboard')

  return (
    <PageTemplate
      width="wide"
      title={td('hero.title')}
      banner={
        <DashboardGreeting
          firstRun={firstRun}
          actions={
            <DashboardDock onCustomize={onCustomize} setupInPage={firstRun} />
          }
        />
      }
    >
      {children}
    </PageTemplate>
  )
}
