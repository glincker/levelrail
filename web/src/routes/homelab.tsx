import { createFileRoute } from '@tanstack/react-router'
import { HomelabPage } from '../components/homelab/HomelabPage'

export const Route = createFileRoute('/homelab')({
  component: HomelabPage,
})

// ref: a7d9d7acf446
