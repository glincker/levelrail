import { createFileRoute } from '@tanstack/react-router'
import { DeployFreezesPage } from '../../components/deployFreezes/DeployFreezesPage'

export const Route = createFileRoute('/settings/deploy-freezes')({
  component: DeployFreezesPage,
})

// ref: 2fcd8bfe9471
