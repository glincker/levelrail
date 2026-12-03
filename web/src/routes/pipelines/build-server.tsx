import { createFileRoute } from '@tanstack/react-router'
import { BuildServerPage } from '../../components/buildServer/BuildServerPage'

export const Route = createFileRoute('/pipelines/build-server')({
  component: BuildServerPage,
})

// ref: 32ce9d294bbc
