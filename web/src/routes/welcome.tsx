import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { OnboardingModal } from '../components/onboarding/OnboardingModal'

export const Route = createFileRoute('/welcome')({
  component: WelcomePage,
})

function WelcomePage() {
  const navigate = useNavigate()
  return <OnboardingModal onClose={() => void navigate({ to: '/' })} />
}
