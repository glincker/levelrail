import { createFileRoute } from '@tanstack/react-router'
import { DeveloperStart } from '../components/onboarding/DeveloperStart'

export const Route = createFileRoute('/start-developer')({
  component: DeveloperStart,
})
