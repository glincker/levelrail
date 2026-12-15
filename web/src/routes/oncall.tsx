import { createFileRoute } from '@tanstack/react-router'
import { OnCallPage } from '../components/oncall/OnCallPage'

export const Route = createFileRoute('/oncall')({
  component: OnCallPage,
})

// ref: 9a883d75299e
