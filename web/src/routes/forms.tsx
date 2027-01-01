import { createFileRoute } from '@tanstack/react-router'
import { FormsInboxPage } from '../components/fleet/FormsInboxPage'

export const Route = createFileRoute('/forms')({
  component: FormsInboxPage,
})

// ref: ccdea7bdda60
