import { createFileRoute } from '@tanstack/react-router'
import { QueuesPage } from '../components/fleet/QueuesPage'

export const Route = createFileRoute('/queues')({
  component: QueuesPage,
})

// ref: 214ecd82933f
