import { createFileRoute } from '@tanstack/react-router'
import { DeveloperStart } from '../components/onboarding/DeveloperStart'

export const Route = createFileRoute('/start-developer')({
  component: DeveloperStart,
})

// ref: c5b3b3749bf6
