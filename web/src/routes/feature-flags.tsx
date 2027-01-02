import { createFileRoute } from '@tanstack/react-router'
import { FeatureFlagsOverviewPage } from '../components/fleet/FeatureFlagsOverviewPage'

export const Route = createFileRoute('/feature-flags')({
  component: FeatureFlagsOverviewPage,
})

// ref: 5bbc9a3a8c1b
