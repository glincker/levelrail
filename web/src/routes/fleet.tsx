import { createFileRoute } from '@tanstack/react-router'
import { FleetPage } from '../components/fleetaudit/FleetPage'

export const Route = createFileRoute('/fleet')({
  component: FleetPage,
})

// ref: 32743e5b2d50
