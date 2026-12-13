import { createFileRoute } from '@tanstack/react-router'
import { FleetPage } from '../components/fleetaudit/FleetPage'

export const Route = createFileRoute('/fleet')({
  component: FleetPage,
})
