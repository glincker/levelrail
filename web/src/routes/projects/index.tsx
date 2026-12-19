import {
  createFileRoute,
  useRouter,
  type ErrorComponentProps,
} from '@tanstack/react-router'
import { Suspense, lazy, useMemo, useState } from 'react'
import { TriangleAlertGlassIcon, FolderGlassIcon } from '@thesvg/ui-react'
import { projectListQueryOptions, useProjects } from '../../queries/projects'
import { ProjectCard, ProjectCardSkeleton } from '../../components/ProjectCard'
import { ListKeyboardHint } from '../../components/ListKeyboardHint'
import { useListKeyboard } from '../../hooks/useListKeyboard'
import { CreateProjectDialog } from '../../components/CreateProjectDialog'
import { useTranslation } from 'react-i18next'
import { useShellMode } from '../../hooks/useViewMode'
import { PageBanner } from '../../components/PageBanner'
import { LazyProjectsDiagram } from '../../components/banners/LazyDiagrams'
import { PageTemplate } from '../../components/shell/PageTemplate'
import { EmptyState } from '../../components/ui/empty-state'
import { Button } from '../../components/ui/button'
import { NativeSelect } from '../../components/ui/native-select'
import {
  PROJECT_SORTS,
  isProjectSort,
  loadProjectPins,
  loadProjectSort,
  sortProjects,
  storeProjectPins,
  storeProjectSort,
  type ProjectSort,
} from '../../lib/projectSort'

const ProjectWall = lazy(
  () => import('../../components/projectWall/ProjectWall'),
)

// Loader primes the Query cache; the component reads it via useProjects().
export const Route = createFileRoute('/projects/')({
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(projectListQueryOptions()),
  validateSearch: (s: Record<string, unknown>): { group?: string } =>
    typeof s.group === 'string' && s.group ? { group: s.group } : {},
  component: ProjectListPage,
  pendingComponent: ProjectListPending,
  errorComponent: ProjectListError,
})

function ProjectListPage() {
  const { mode } = useShellMode()
  return mode === 'canvas' ? (
    <Suspense fallback={null}>
      <ProjectWall />
    </Suspense>
  ) : (
    <ClassicProjectList />
  )
}

function ClassicProjectList() {
  const { data: unsorted } = useProjects()
  const [sort, setSort] = useState<ProjectSort>(loadProjectSort)
  const [pins, setPins] = useState<string[]>(loadProjectPins)
  const projects = useMemo(
    () => sortProjects(unsorted, sort, pins),
    [unsorted, sort, pins],
  )
  const togglePin = (id: string) => {
    const next = pins.includes(id)
      ? pins.filter((p) => p !== id)
      : [...pins, id]
    setPins(next)
    storeProjectPins(next)
  }
  const {
    setContainer: setListContainer,
    hintOpen,
    closeHint,
  } = useListKeyboard<HTMLUListElement>()

  const { t } = useTranslation('common')
  const isEmpty = projects.length === 0
  const size = isEmpty ? 'hero' : 'compact'

  return (
    <PageTemplate
      title={t('banners.projects.title')}
      banner={
        <PageBanner
          icon={<FolderGlassIcon size="1.4em" />}
          titleKey="common:banners.projects.title"
          descriptionKey={
            isEmpty
              ? 'common:banners.projects.description'
              : 'common:banners.projects.compactDescription'
          }
          descriptionText={
            isEmpty
              ? undefined
              : t('banners.projects.count', { count: projects.length })
          }
          action={isEmpty ? undefined : <CreateProjectDialog />}
          illustration={<LazyProjectsDiagram size={size} />}
          size={size}
        />
      }
    >
      {isEmpty ? (
        <EmptyState
          icon={<FolderGlassIcon className="size-6" />}
          title={t('projectsPage.empty.title')}
          description={t('projectsPage.empty.description')}
          action={<CreateProjectDialog />}
        />
      ) : (
        <>
          <ListKeyboardHint open={hintOpen} onClose={closeHint} />
          <div className="flex items-center justify-end gap-2">
            <label
              htmlFor="projects-sort"
              className="text-xs text-muted-foreground"
            >
              {t('projectsPage.sort.label')}
            </label>
            <NativeSelect
              id="projects-sort"
              value={sort}
              onChange={(e) => {
                const v = e.target.value
                if (!isProjectSort(v)) return
                setSort(v)
                storeProjectSort(v)
              }}
            >
              {PROJECT_SORTS.map((s) => (
                <option key={s} value={s}>
                  {t(`projectsPage.sort.${s}`)}
                </option>
              ))}
            </NativeSelect>
          </div>
          <div className="@container">
            <ul
              ref={(el) => {
                setListContainer(el)
              }}
              aria-label={t('banners.projects.title')}
              className="grid gap-3 @xl:grid-cols-2 @4xl:grid-cols-3"
            >
              {projects.map((project) => (
                <li key={project.id} data-list-row className="min-w-0">
                  <ProjectCard
                    project={project}
                    pinned={pins.includes(project.id)}
                    onTogglePin={togglePin}
                  />
                </li>
              ))}
            </ul>
          </div>
        </>
      )}
    </PageTemplate>
  )
}

function ProjectListError({ error, reset }: ErrorComponentProps) {
  const { t } = useTranslation('common')
  const router = useRouter()
  return (
    <PageTemplate title={t('banners.projects.title')}>
      <EmptyState
        kind="error"
        icon={<TriangleAlertGlassIcon className="size-5" />}
        title={t('projectsPage.error.title')}
        description={t('projectsPage.error.description', {
          error: error instanceof Error ? error.message : '',
        })}
        action={
          <Button
            size="sm"
            variant="outline"
            onClick={() => {
              reset()
              void router.invalidate()
            }}
          >
            {t('projectsPage.error.retry')}
          </Button>
        }
      />
    </PageTemplate>
  )
}

function ProjectListPending() {
  const { t } = useTranslation('common')
  return (
    <PageTemplate title={t('banners.projects.title')}>
      <div className="@container">
        <div className="grid gap-3 @xl:grid-cols-2 @4xl:grid-cols-3">
          {Array.from({ length: 3 }, (_, i) => (
            <ProjectCardSkeleton key={i} />
          ))}
        </div>
      </div>
    </PageTemplate>
  )
}
