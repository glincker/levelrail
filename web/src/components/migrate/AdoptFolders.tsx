import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { AppLogo } from '@/components/apps/AppMetaChips'
import { Badge } from '@/components/ui/badge'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  useMoveFolderProject,
  useScanFolder,
  type AdoptFolderProject,
} from '../../queries/adoptFolders'
import type { AdoptNote } from '../../queries/adoptDiscovery'

function NoteList({ title, notes }: { title: string; notes: AdoptNote[] }) {
  if (notes.length === 0) return null
  return (
    <div className="text-sm">
      <h4 className="font-medium">{title}</h4>
      <ul className="list-disc ps-5">
        {notes.map((n, i) => (
          <li key={`${n.code}-${i}`} className="break-all">
            {n.subject ? `${n.subject}: ` : ''}
            {n.message}
          </li>
        ))}
      </ul>
    </div>
  )
}

function ProjectCard({
  root,
  project,
}: {
  root: string
  project: AdoptFolderProject
}) {
  const { t } = useTranslation('migrate')
  const { t: tn } = useTranslation('adoptNext')
  const move = useMoveFolderProject()
  const [name, setName] = useState(project.app_name)
  const [reviewed, setReviewed] = useState(false)
  const blocked = project.blockers.length > 0 || project.running
  return (
    <section className="bg-card space-y-3 rounded-lg border p-4">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="font-semibold break-all">{project.name}</h3>
        {project.running && (
          <Badge variant="warning">{t('adopt.folders.running')}</Badge>
        )}
        <span className="text-muted-foreground text-xs break-all">
          {project.path}
        </span>
      </div>
      <ul className="flex flex-wrap gap-2">
        {project.services.map((s) => (
          <li
            key={s.name}
            className="flex items-center gap-2 rounded-md border p-2 text-sm"
          >
            <AppLogo image={s.image} />
            <span>
              <span className="font-medium">{s.name}</span>
              <span className="text-muted-foreground block text-xs break-all">
                {s.image}
              </span>
            </span>
          </li>
        ))}
      </ul>
      {project.volumes.length > 0 && (
        <ul className="space-y-1 text-sm">
          {project.volumes.map((v) => (
            <li key={`${v.service}-${v.target}`} className="break-all">
              <Badge variant={v.missing ? 'warning' : 'info'}>
                {v.missing
                  ? t('adopt.folders.missing')
                  : t(`adopt.folders.${v.kind}`)}
              </Badge>{' '}
              {v.source} {'->'} {v.service}:{v.target}
            </li>
          ))}
        </ul>
      )}
      {project.env.length > 0 && (
        <div className="text-sm">
          <p>{t('adopt.folders.envNames', { n: project.env.length })}</p>
          <ul className="mt-1 flex flex-wrap gap-1">
            {project.env.map((e) => (
              <li key={e.name}>
                <Badge variant={e.secret ? 'warning' : 'info'}>
                  {e.secret ? t('adopt.secretName', { name: e.name }) : e.name}
                </Badge>
              </li>
            ))}
          </ul>
        </div>
      )}
      <NoteList title={t('adopt.folders.blockers')} notes={project.blockers} />
      <NoteList title={t('adopt.cannotCarry')} notes={project.warnings} />
      {move.data ? (
        <Banner variant="info" title={t('adopt.folders.moved')}>
          <ul>
            {move.data.volumes.map((v) => (
              <li key={v.dest} className="break-all">
                {t(`adopt.folders.status.${v.status}`)}: {v.source}
              </li>
            ))}
          </ul>
          <Button
            size="sm"
            className="mt-2"
            render={
              <Link
                to="/apps/$name"
                params={{ name: move.data.services[0] ?? move.data.app }}
              />
            }
            nativeButton={false}
          >
            {tn('openApp', {
              name: move.data.services[0] ?? move.data.app,
            })}
          </Button>
        </Banner>
      ) : (
        !blocked && (
          <div className="flex flex-wrap items-center gap-3">
            <Input
              className="max-w-56"
              aria-label={t('adopt.folders.appName')}
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
            <label className="flex items-center gap-2 text-sm">
              <input
                type="checkbox"
                checked={reviewed}
                onChange={(e) => setReviewed(e.target.checked)}
              />
              {t('adopt.folders.reviewed')}
            </label>
            <Button
              size="sm"
              disabled={!reviewed || !name || move.isPending}
              onClick={() =>
                move.mutate({ path: root, project: project.path, name })
              }
            >
              {move.isPending
                ? t('adopt.folders.moving')
                : t('adopt.folders.move')}
            </Button>
          </div>
        )
      )}
      {move.isError && <Banner variant="critical" title={move.error.message} />}
    </section>
  )
}

export function AdoptFolders({
  bare = false,
}: {
  /** The place it is shown in has its own heading. */
  bare?: boolean
}) {
  const { t } = useTranslation('migrate')
  const scan = useScanFolder()
  const [path, setPath] = useState('')
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (path.trim()) scan.mutate(path.trim())
  }
  return (
    <div className="space-y-3">
      {bare ? null : (
        <h2 className="text-base font-semibold">{t('adopt.folders.title')}</h2>
      )}
      <p className="text-muted-foreground text-sm">
        {t('adopt.folders.intro')}
      </p>
      <form className="flex flex-wrap gap-2" onSubmit={submit}>
        <Input
          className="max-w-md"
          aria-label={t('adopt.folders.path')}
          placeholder="/srv/stacks"
          value={path}
          onChange={(e) => setPath(e.target.value)}
        />
        <Button
          type="submit"
          variant="outline"
          disabled={scan.isPending || !path.trim()}
        >
          {t('adopt.folders.find')}
        </Button>
      </form>
      {scan.isError && <Banner variant="critical" title={scan.error.message} />}
      {scan.data?.truncated && (
        <Banner variant="warning" title={t('adopt.folders.truncated')} />
      )}
      {scan.data?.projects.length === 0 && (
        <p className="text-sm">{t('adopt.folders.empty')}</p>
      )}
      {scan.data?.projects.map((p) => (
        <ProjectCard
          key={`${scan.data.root}:${p.path}`}
          root={scan.data.root}
          project={p}
        />
      ))}
    </div>
  )
}

// ref: 0bbb1bd2322f
