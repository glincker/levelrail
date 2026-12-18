import { Link, useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ChevronDownGlassIcon,
  DatabaseGlassIcon,
  PackageGlassIcon,
  RocketGlassIcon,
} from '@thesvg/ui-react'
import { buttonVariants } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { cn } from '@/lib/utils'
import { startCreateInProject } from '../../lib/createProject'

/** Split button: New app is the primary action, database and template sit in the menu. */
export function ProjectNewMenu({ projectId }: { projectId: string }) {
  const { t } = useTranslation('createFrom')
  const navigate = useNavigate()
  const pick = () => {
    startCreateInProject(projectId)
  }
  return (
    <div
      role="group"
      aria-label={t('project.actions')}
      className="inline-flex items-center"
    >
      <Link
        to="/apps/new"
        onClick={pick}
        className={cn(buttonVariants({ size: 'sm' }), 'rounded-r-none')}
      >
        <RocketGlassIcon size="1.4em" aria-hidden="true" />
        {t('project.newApp')}
      </Link>
      <DropdownMenu>
        <DropdownMenuTrigger
          aria-label={t('project.moreOptions')}
          className={cn(
            buttonVariants({ size: 'sm' }),
            'rounded-l-none border-l border-primary-foreground/20 px-1.5',
          )}
        >
          <ChevronDownGlassIcon size="1.4em" aria-hidden="true" />
        </DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem
            onClick={() => {
              pick()
              void navigate({ to: '/databases', search: { create: '1' } })
            }}
          >
            <DatabaseGlassIcon aria-hidden="true" />
            {t('project.newDatabase')}
          </DropdownMenuItem>
          <DropdownMenuItem
            onClick={() => {
              pick()
              void navigate({ to: '/templates' })
            }}
          >
            <PackageGlassIcon aria-hidden="true" />
            {t('project.template')}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  )
}

// ref: 43b8194918dc
