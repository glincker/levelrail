import { useMemo, useState } from 'react'
import { Link, useNavigate, useSearch } from '@tanstack/react-router'
import { FolderGlassIcon } from '@thesvg/ui-react'
import { useProjects } from '../../queries/projects'
import { CreateProjectDialog } from '../CreateProjectDialog'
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
  type ProjectSort,
} from '../../lib/projectSort'
import { ProjectGroupFilter } from '../projectGroups/ProjectGroupFilter'
import { filterByGroup, groupNames } from '../projectGroups/groupFilter'
import { useProjectsGroups } from '../../queries/projectGroups'
import { ProjectWallCard } from './ProjectWallCard'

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
  const projects = useMemo(() => {
    const q = query.trim().toLowerCase()
    const named = sortProjects(all, sort, loadProjectPins()).filter(
      (p) => !q || p.name.toLowerCase().includes(q),
    )
    return filterByGroup(named, byProject, group)
  }, [all, sort, query, byProject, group])
  const list = layout === 'list'

  if (all.length === 0) {
    return (
      <EmptyState
        icon={<FolderGlassIcon className="size-6" />}
        title={t('wall.empty.title')}
        description={t('wall.empty.description')}
        action={<CreateProjectDialog />}
        secondaryAction={
          <Button size="sm" variant="outline" render={<Link to="/templates" />}>
            {t('wall.empty.templates')}
          </Button>
        }
      />
    )
  }
  return (
    <section aria-labelledby="wall-title" className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <h1 id="wall-title" className="me-auto text-lg font-semibold">
          {t('wall.title')}
        </h1>
        <Input
          type="search"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          aria-label={t('wall.search')}
          placeholder={t('wall.search')}
          className="h-8 w-48"
        />
        <ProjectGroupFilter names={names} value={group} onChange={setGroup} />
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
        <CreateProjectDialog />
      </div>
      {projects.length === 0 ? (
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
      ) : (
        <ul
          aria-label={t('wall.title')}
          className={
            list ? 'grid gap-2' : 'grid gap-3 sm:grid-cols-2 xl:grid-cols-3'
          }
        >
          {projects.map((p) => (
            <li key={p.id} className="min-w-0">
              <ProjectWallCard project={p} list={list} />
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

// ref: 58b6e10020a5
