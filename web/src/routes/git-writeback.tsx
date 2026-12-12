import { createFileRoute } from '@tanstack/react-router'
import { GitWritebackPage } from '../components/gitwriteback/GitWritebackPage'

export const Route = createFileRoute('/git-writeback')({
  component: GitWritebackPage,
})
