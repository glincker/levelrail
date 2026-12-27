import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import type { Ability } from '@/types/token'

const NEXT = {
  apps: { to: '/apps', label: 'openApps' },
  projects: { to: '/projects', label: 'createProject' },
  organizations: { to: '/settings/organizations', label: 'createOrganization' },
  nodes: { to: '/nodes', label: 'addServer' },
} as const

/** Empty-state button leading to where the first item is made. */
export function EmptyNextAction({
  next,
  ability = 'write',
}: {
  next: keyof typeof NEXT
  ability?: Ability
}) {
  const { t } = useTranslation('emptyNext')
  const { can } = useAbilities()
  if (!can(ability)) return null
  const { to, label } = NEXT[next]
  return (
    <Button variant="outline" size="sm" render={<Link to={to} />}>
      {t(label)}
    </Button>
  )
}

// ref: 75c28d4c8e36
