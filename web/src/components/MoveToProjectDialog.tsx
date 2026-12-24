import { useState } from 'react'
import {
  ArrowLeftRightGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { toast } from '@/components/ui/toast'
import { useSetAppProject } from '../queries/apps'
import { useSetDatabaseProject } from '../queries/databases'
import { useProjectListOptional } from '../queries/projects'

// No-project sentinel, mirrors MoveToNodeDialog's own LOCAL_NODE_VALUE
// exactly and for the identical reason: base-ui's Select can't use an
// empty string as an item value, but both PUT .../project endpoints
// treat an empty project_id as "no project" (setAppProject/
// setDatabaseProject's own doc comments in queries/apps.ts and
// queries/databases.ts).
const NO_PROJECT_VALUE = '__none__'

type MoveToProjectKind = 'app' | 'database'

// One dialog shared by both the app and database Overview sections,
// the exact same reasoning MoveToNodeDialog's own doc comment gives for
// sharing one component instead of two near-identical ones: only which
// PUT .../project endpoint gets called differs.
export function MoveToProjectDialog({
  kind,
  name,
  currentProjectId,
}: {
  kind: MoveToProjectKind
  name: string
  currentProjectId?: string
}) {
  const [open, setOpen] = useState(false)
  const [targetProjectId, setTargetProjectId] = useState(NO_PROJECT_VALUE)
  const setAppProject = useSetAppProject()
  const setDatabaseProject = useSetDatabaseProject()
  const mutation = kind === 'app' ? setAppProject : setDatabaseProject
  // Optional convenience only, see useProjectListOptional's own doc
  // comment: a failure to list projects must degrade to "no projects
  // available" rather than crash the Overview page this trigger lives
  // on.
  const projectList = useProjectListOptional()
  const projects = projectList.data ?? []

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (next) {
      // Pre-select the resource's actual current project so the dialog
      // reads as "here's where it is, pick somewhere else", mirroring
      // MoveToNodeDialog's own handleOpenChange.
      setTargetProjectId(currentProjectId || NO_PROJECT_VALUE)
    } else {
      setAppProject.reset()
      setDatabaseProject.reset()
    }
  }

  const resolvedTarget =
    targetProjectId === NO_PROJECT_VALUE ? '' : targetProjectId
  const isNoop = (currentProjectId ?? '') === resolvedTarget

  function handleMove() {
    mutation.mutate(
      { name, projectId: resolvedTarget },
      {
        onSuccess: () => {
          setOpen(false)
          toast.add({
            title: `${kind === 'app' ? 'App' : 'Database'} "${name}" moved.`,
            type: 'success',
          })
        },
      },
    )
  }

  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() => {
          handleOpenChange(true)
        }}
      >
        <ArrowLeftRightGlassIcon className="size-5" aria-hidden="true" />
        Move
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="sm"
        title={<>Move &ldquo;{name}&rdquo; to a project</>}
        subtitle={
          <>
            Purely organizational: this doesn&apos;t change how {name} runs or
            who can see it.
          </>
        }
        focusBody
      >
        <div className="grid gap-4">
          {projects.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              No projects yet. Create one from the Projects page first.
            </p>
          ) : (
            <div className="space-y-1.5">
              <label
                htmlFor="move-target-project"
                className="text-sm font-medium text-foreground"
              >
                Move to
              </label>
              <Combobox
                id="move-target-project"
                value={targetProjectId}
                options={[
                  {
                    value: NO_PROJECT_VALUE,
                    label: `No project${currentProjectId ? '' : ' (current)'}`,
                  },
                  ...projects.map((p) => ({ value: p.id, label: p.name })),
                ]}
                searchPlaceholder="Search projects..."
                onValueChange={(value) => {
                  if (value) {
                    setTargetProjectId(value)
                  }
                }}
              />
            </div>
          )}

          {mutation.isError ? (
            <p className="flex items-start gap-1.5 text-sm text-destructive">
              <TriangleAlertGlassIcon
                className="mt-0.5 size-6 shrink-0 text-tone-warning"
                aria-hidden="true"
              />
              {mutation.error.message}
            </p>
          ) : null}

          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                handleOpenChange(false)
              }}
            >
              Cancel
            </Button>
            <Button
              type="button"
              disabled={mutation.isPending || projects.length === 0 || isNoop}
              onClick={handleMove}
            >
              {mutation.isPending ? 'Moving...' : 'Move'}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}
