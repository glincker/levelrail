import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  DatabaseGlassIcon,
  PackageGlassIcon,
  RocketGlassIcon,
} from '@thesvg/ui-react'
import { buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { startCreateInProject } from '../../lib/createProject'

/** New app, database and template links that carry this project into the flow. */
export function ProjectCreateActions({ projectId }: { projectId: string }) {
  const { t } = useTranslation('createFrom')
  const pick = () => {
    startCreateInProject(projectId)
  }
  return (
    <div
      role="group"
      aria-label={t('project.actions')}
      className="flex flex-wrap items-center gap-2"
    >
      <Link
        to="/apps/new"
        onClick={pick}
        className={cn(buttonVariants({ size: 'sm' }))}
      >
        <RocketGlassIcon size="1.4em" aria-hidden="true" />
        {t('project.newApp')}
      </Link>
      <Link
        to="/databases"
        search={{ create: '1' }}
        onClick={pick}
        className={cn(buttonVariants({ variant: 'outline', size: 'sm' }))}
      >
        <DatabaseGlassIcon size="1.4em" aria-hidden="true" />
        {t('project.newDatabase')}
      </Link>
      <Link
        to="/templates"
        onClick={pick}
        className={cn(buttonVariants({ variant: 'outline', size: 'sm' }))}
      >
        <PackageGlassIcon size="1.4em" aria-hidden="true" />
        {t('project.template')}
      </Link>
    </div>
  )
}

// ref: 6cbd541b2167
