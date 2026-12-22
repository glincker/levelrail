import { createFileRoute } from '@tanstack/react-router'
import { ServerLinksPage } from '../components/server-links/ServerLinksPage'

export const Route = createFileRoute('/server-links')({
  component: ServerLinksPage,
})

// ref: 102293fcffb0
