import { createFileRoute } from '@tanstack/react-router'
import { LaunchPage } from '../components/launch/LaunchPage'

export const Route = createFileRoute('/launch')({
  component: LaunchPage,
})

// ref: 09b079614d03
