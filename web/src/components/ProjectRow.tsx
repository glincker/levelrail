import { Link } from '@tanstack/react-router'
import {
  ChevronRightGlassIcon,
  FolderGlassIcon,
  PinGlassIcon,
  PinGlassOutlineIcon,
} from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { CloneProjectDialog } from './projects/CloneProjectDialog'
import { DeleteProjectDialog } from './DeleteProjectDialog'
import type { ProjectResource } from '../types/projectDetail'
import { formatDateTime } from '@/lib/formatDate'
import { TruncatedText } from '@/components/ui/TruncatedText'

// Shared column grid between the sticky header (routes/projects/index.tsx)
// and every row below, mirroring NODE_LIST_GRID's own shape: unlike
// AppRow/DatabaseRow the row itself is not a whole-row Link, since the
// trailing column holds both a "View" link and DeleteProjectDialog's
// own interactive Dialog trigger as sibling controls (nesting a Dialog
// trigger inside a whole-row Link would nest two interactive elements,
// the same reasoning NodeRow's own comment gives).
export const PROJECT_LIST_GRID =
  'grid grid-cols-[2rem_minmax(0,1.5fr)_minmax(0,1fr)_auto] items-center gap-3'

// Rows only (not the header): phones drop a column and stack the date under the name.
const PHONE_ROW_GRID = 'max-sm:grid-cols-[2rem_minmax(0,1fr)_auto]'

function formatProjectDate(iso: string): string {
  return formatDateTime(new Date(iso))
}

export function ProjectRow({
  project,
  pinned,
  onTogglePin,
}: {
  project: ProjectResource
  pinned?: boolean
  onTogglePin?: (id: string) => void
}) {
  const { t: tp } = useTranslation('panelCopy')
  const { t } = useTranslation('common')
  const PinIcon = pinned ? PinGlassIcon : PinGlassOutlineIcon
  return (
    <div
      className={`${PROJECT_LIST_GRID} ${PHONE_ROW_GRID} h-full w-full border-b border-border px-4 py-3`}
    >
      <span className="flex size-8 shrink-0 items-center justify-center rounded-md bg-muted text-muted-foreground">
        <FolderGlassIcon className="size-5" aria-hidden="true" />
      </span>

      <span className="flex min-w-0 flex-col sm:contents">
        <TruncatedText
          as="span"
          text={project.name}
          className="min-w-0 truncate text-sm font-medium text-foreground"
        />

        <TruncatedText
          as="span"
          text={formatProjectDate(project.created_at)}
          className="min-w-0 truncate text-xs text-muted-foreground"
        />
      </span>

      <span className="flex shrink-0 items-center gap-2 justify-self-end">
        {onTogglePin ? (
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-pressed={pinned}
            aria-label={t(
              pinned ? 'projectsPage.list.unpin' : 'projectsPage.list.pin',
              { name: project.name },
            )}
            onClick={() => {
              onTogglePin(project.id)
            }}
          >
            <PinIcon className="size-5" aria-hidden="true" />
          </Button>
        ) : null}
        <Button
          variant="outline"
          size="sm"
          render={<Link to="/projects/$id" params={{ id: project.id }} />}
        >
          {tp('more.view')}
          <ChevronRightGlassIcon className="size-5" aria-hidden="true" />
        </Button>
        <CloneProjectDialog
          projectId={project.id}
          projectName={project.name}
          size="icon-sm"
        />
        <DeleteProjectDialog id={project.id} name={project.name} />
      </span>
    </div>
  )
}

// Backs the list route's pendingComponent, matching PROJECT_LIST_GRID
// exactly so the skeleton doesn't jump when real rows swap in, same
// reasoning NodeRow's own RowSkeleton comment gives.
export function RowSkeleton() {
  return (
    <div
      className={`${PROJECT_LIST_GRID} ${PHONE_ROW_GRID} border-b border-border px-4 py-3`}
      aria-hidden="true"
    >
      <div className="size-8 animate-pulse motion-reduce:animate-none rounded-md bg-muted" />
      <div className="flex min-w-0 flex-col gap-1 sm:contents">
        <div className="h-4 w-32 animate-pulse motion-reduce:animate-none rounded bg-muted" />
        <div className="h-4 w-24 animate-pulse motion-reduce:animate-none rounded bg-muted" />
      </div>
      <div className="h-6 w-28 animate-pulse motion-reduce:animate-none justify-self-end rounded bg-muted" />
    </div>
  )
}
