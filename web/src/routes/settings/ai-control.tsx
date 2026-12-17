import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/settings/ai-control')({
  component: RouteComponent,
})

function RouteComponent() {
  return <div>Hello "/settings/ai-control"!</div>
}
