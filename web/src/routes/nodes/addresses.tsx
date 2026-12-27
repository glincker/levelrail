import { createFileRoute } from '@tanstack/react-router'
import { NetworkRegisterPage } from '../../components/nodes/NetworkRegisterPage'

export const Route = createFileRoute('/nodes/addresses')({
  component: NetworkRegisterPage,
})

// ref: 4b3e7785b770
