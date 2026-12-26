import { useMemo, useState } from 'react'
import { Link, useNavigate, useSearch } from '@tanstack/react-router'
import { FolderGlassIcon } from '@thesvg/ui-react'
import { useProjects } from '../../queries/projects'
import { CreateProjectDialog } from '../CreateProjectDialog'
import { ImportProjectButton } from '../projects/ImportProjectButton'
import { ListKeyboardHint } from '../ListKeyboardHint'
import { useListKeyboard } from '../../hooks/useListKeyboard'
import { useShellMode } from '../../hooks/useViewMode'
import { EmptyState } from '../ui/empty-state'
import { Input } from '../ui/input'
import { NativeSelect } from '../ui/native-select'
import { Button } from '../ui/button'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import {
  PROJECT_SORTS,
  isProjectSort,
  loadProjectSort,
  loadProjectPins,
  sortProjects,
  storeProjectSort,
  storeProjectPins,
  type ProjectSort,
} from '../../lib/projectSort'
import { ProjectGroupFilter } from '../projectGroups/ProjectGroupFilter'
import { filterByGroup, groupNames } from '../projectGroups/groupFilter'
import { useProjectsGroups } from '../../queries/projectGroups'
import { ProjectWallCard } from './ProjectWallCard'
import { healthOf, useBoardData, type BoardData } from './boardData'
import { searchProjects } from './projectSearch'
import { NewProjectTile, RecentDeploys, UnassignedCard } from './BoardSections'
import { useSectionPrefs } from './viewPrefs'
import { ViewMenu } from './ViewMenu'

type Layout = 'grid' | 'list'
const LAYOUT_KEY = 'levelrail.projects.wallLayout'

function loadLayout(): Layout {
  try {
    return localStorage.getItem(LAYOUT_KEY) === 'list' ? 'list' : 'grid'
  } catch {
    return 'grid'
  }
}

export default function ProjectWall() {
  const t = useUntypedNamespaceT('canvas')
  const { data: all } = useProjects()
  const [sort, setSort] = useState<ProjectSort>(loadProjectSort)
  const [layout, setLayout] = useState<Layout>(loadLayout)
  const [query, setQuery] = useState('')
  const group =
    useSearch({
      strict: false,
      select: (s) => (s as { group?: string }).group,
    }) ?? ''
  const navigate = useNavigate()
  const setGroup = (name: string) =>
    void navigate({
      to: '.',
      search: ((prev: Record<string, unknown>) => ({
        ...prev,
        group: name || undefined,
      })) as never,
      replace: true,
    })
  const byProject = useProjectsGroups(all.map((p) => p.id))
  const names = useMemo(() => groupNames(byProject), [byProject])
  const data = useBoardData()
  const projects = useMemo(() => {
    const named = searchProjects(
      sortProjects(all, sort, loadProjectPins()),
      query,
      [...data.apps, ...data.databases],
    )
    return filterByGroup(named, byProject, group)
  }, [all, sort, query, byProject, group, data.apps, data.databases])
  const list = layout === 'list'
  const [pins, setPins] = useState<string[]>(loadProjectPins)
  const togglePin = (id: string) => {
    const next = pins.includes(id)
      ? pins.filter((p) => p !== id)
      : [...pins, id]
    setPins(next)
    storeProjectPins(next)
  }
  const { visible, toggle } = useSectionPrefs()
  const canvas = useShellMode().mode === 'canvas'
  const { setContainer, hintOpen, closeHint } =
    useListKeyboard<HTMLUListElement>()
  const filtering = query.trim() !== '' || group !== ''
  const none = all.length === 0
  const showTile = visible.newTile && !filtering
  const showUnassigned = visible.unassigned && !filtering && data.ready
  const gridClass = list
    ? 'grid gap-3'
    : 'grid gap-4 @xl:grid-cols-2 @5xl:grid-cols-3'

  return (
    <section aria-labelledby="wall-title" className="@container space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        <div className="me-auto min-w-0">
          <h1 id="wall-title" className="text-xl font-semibold">
            {t('wall.title')}
          </h1>
          {visible.summary ? (
            <Summary projects={all.length} data={data} />
          ) : null}
        </div>
        {none ? null : (
          <>
            <Input
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              aria-label={t('wall.search')}
              placeholder={t('wall.search')}
              className="h-8 w-full @md:w-72"
            />
            <ProjectGroupFilter
              names={names}
              value={group}
              onChange={setGroup}
            />
            <NativeSelect
              aria-label={t('wall.sort')}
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
                  {t(`wall.sorts.${s}`)}
                </option>
              ))}
            </NativeSelect>
            <Button
              size="sm"
              variant="outline"
              aria-pressed={list}
              onClick={() => {
                const next: Layout = list ? 'grid' : 'list'
                setLayout(next)
                try {
                  localStorage.setItem(LAYOUT_KEY, next)
                } catch {
                  // storage blocked, keep the in-memory choice
                }
              }}
            >
              {list ? t('wall.layoutGrid') : t('wall.layoutList')}
            </Button>
          </>
        )}
        <ViewMenu visible={visible} onToggle={toggle} />
        <ImportProjectButton />
        <CreateProjectDialog />
      </div>
      {none ? (
        <EmptyState
          icon={<FolderGlassIcon className="size-6" />}
          title={t('wall.empty.title')}
          description={t('wall.empty.description')}
          action={<CreateProjectDialog />}
          secondaryAction={
            <Button
              size="sm"
              variant="outline"
              render={<Link to="/templates" />}
            >
              {t('wall.empty.templates')}
            </Button>
          }
        />
      ) : null}
      {!none && projects.length === 0 ? (
        <EmptyState
          kind="no-results"
          icon={<FolderGlassIcon className="size-6" />}
          title={t('wall.noMatch.title')}
          description={t('wall.noMatch.description')}
          action={
            <Button
              size="sm"
              variant="outline"
              onClick={() => {
                setQuery('')
                setGroup('')
              }}
            >
              {t('wall.noMatch.clear')}
            </Button>
          }
        />
      ) : null}
      <ListKeyboardHint open={hintOpen} onClose={closeHint} />
      <div className={gridClass}>
        {projects.length > 0 ? (
          <ul
            ref={(el) => {
              setContainer(el)
            }}
            aria-label={t('wall.title')}
            className="contents"
          >
            {projects.map((p) => (
              <li key={p.id} data-list-row className="min-w-0">
                <ProjectWallCard
                  project={p}
                  list={list}
                  showMap={visible.maps}
                  data={data}
                  pinned={pins.includes(p.id)}
                  onTogglePin={togglePin}
                  canvas={canvas}
                />
              </li>
            ))}
          </ul>
        ) : null}
        {showUnassigned ? <UnassignedCard data={data} /> : null}
        {showTile ? <NewProjectTile /> : null}
      </div>
      {visible.activity && !filtering ? <RecentDeploys data={data} /> : null}
    </section>
  )
}

function Summary({ projects, data }: { projects: number; data: BoardData }) {
  const t = useUntypedNamespaceT('canvas')
  const health = healthOf([...data.apps, ...data.databases])
  return (
    <p
      aria-live="polite"
      className="flex flex-wrap gap-x-3 text-sm text-muted-foreground"
    >
      <span>{t('board.summary.projects', { count: projects })}</span>
      {data.ready ? (
        <span>
          {t('wall.online', { online: health.online, total: health.total })}
        </span>
      ) : null}
      {data.deploysReady ? (
        <span>
          {t('board.summary.today', {
            count: data.today,
            shown: data.todayIsFloor ? `${data.today}+` : data.today,
          })}
        </span>
      ) : null}
    </p>
  )
}

// ref: 58b6e10020a5
