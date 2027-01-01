import { createFileRoute } from '@tanstack/react-router'
import { InstaboxHubPage } from '../../components/instaboxHub/InstaboxHubPage'

export const Route = createFileRoute('/hubs/instabox')({
  component: InstaboxHubPage,
})

// ref: 4456976ed7d4
