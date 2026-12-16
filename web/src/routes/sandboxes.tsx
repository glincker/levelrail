import { createFileRoute } from '@tanstack/react-router'
import { SandboxesPage } from '../components/sandboxes/SandboxesPage'

export const Route = createFileRoute('/sandboxes')({
  component: SandboxesPage,
})

// ref: c34803c35cf1
