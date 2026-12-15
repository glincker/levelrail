import { createFileRoute } from '@tanstack/react-router'
import { HubIndexPage } from '../../components/hubs/HubIndexPage'

export const Route = createFileRoute('/hubs/')({
  component: HubIndexPage,
})

// ref: a01ba518114c
