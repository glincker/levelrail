import { createFileRoute } from '@tanstack/react-router'
import { AutoscalingPage } from '../components/fleet/AutoscalingPage'

export const Route = createFileRoute('/autoscaling')({
  component: AutoscalingPage,
})

// ref: 4468d0d61d85
