import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { PackageGlassIcon } from '@thesvg/ui-react'
import { buttonVariants } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { cn } from '@/lib/utils'
import { ProjectCreateActions } from '../projects/ProjectCreateActions'

// An app is tagged from its own Overview page, so link straight there.
export function EnvironmentNoApps({
  projectId,
  environmentName,
  projectApps,
}: {
  projectId: string
  environmentName: string
  projectApps: string[]
}) {
  const { t } = useTranslation('environments')
  const hasApps = projectApps.length > 0
  return (
    <EmptyState
      icon={<PackageGlassIcon className="size-6" />}
      title={t('noApps.title', { name: environmentName })}
      description={t(hasApps ? 'noApps.tag' : 'noApps.create')}
    >
      {hasApps ? (
        <ul
          aria-label={t('noApps.listLabel')}
          className="flex max-h-40 max-w-xl flex-wrap justify-center gap-2 overflow-y-auto"
        >
          {projectApps.map((name) => (
            <li key={name}>
              <Link
                to="/apps/$name/overview"
                params={{ name }}
                className={cn(
                  buttonVariants({ variant: 'outline', size: 'sm' }),
                )}
              >
                {name}
              </Link>
            </li>
          ))}
        </ul>
      ) : (
        <ProjectCreateActions projectId={projectId} />
      )}
    </EmptyState>
  )
}

// ref: 938f6f7b3ab8
