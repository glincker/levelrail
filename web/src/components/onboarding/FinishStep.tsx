import { Link } from '@tanstack/react-router'
import { ArrowRightGlassIcon, CircleCheckGlassIcon } from '@thesvg/ui-react'
import { buttonVariants } from '@/components/ui/button'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { TemplateLogoTile } from '../TemplateLogoTile'
import { SampleAppDeploy } from './SampleAppDeploy'
import { useStepDone } from './useStepDone'

const QUIET = [
  { key: 'invite', to: '/settings/users', search: { invite: 1 } },
  { key: 'source', to: '/settings/github-app', search: undefined },
  { key: 'database', to: '/databases', search: { create: '1' } },
  { key: 'agent', to: '/settings/agents', search: undefined },
  { key: 'guide', to: '/get-started', search: undefined },
] as const

const STATUS = [
  { key: 'address', to: '/domains', hash: 'access' },
  { key: 'backups', to: '/settings/backup-targets', hash: undefined },
  { key: 'email', to: '/settings/email', hash: undefined },
] as const

// Catalog ids: a static site, a database and one popular app.
const STARTERS = ['nginx', 'postgres', 'gitea'] as const

/** FinishStep shows what is set up and offers real first actions. */
export function FinishStep() {
  const t = useUntypedNamespaceT('onboarding')
  // Only admins reach this step.
  const done = useStepDone(true)
  return (
    <div className="space-y-3">
      <ul
        aria-label={t('finish.statusLabel')}
        className="divide-y divide-border rounded-lg border border-border"
      >
        {STATUS.map((item) => (
          <li
            key={item.key}
            className="flex min-h-10 items-center justify-between gap-3 px-3 py-1.5 text-sm"
          >
            <span className="min-w-0">{t(`steps.${item.key}.label`)}</span>
            {done.has(item.key) ? (
              <span className="flex items-center gap-1.5 text-muted-foreground">
                <CircleCheckGlassIcon
                  aria-hidden="true"
                  className="size-4 text-tone-success"
                />
                {t('finish.set')}
              </span>
            ) : (
              <Link
                to={item.to}
                hash={item.hash}
                aria-label={`${t('setUp')}: ${t(`steps.${item.key}.label`)}`}
                className={buttonVariants({ size: 'sm', variant: 'ghost' })}
              >
                {t('setUp')}
                <ArrowRightGlassIcon aria-hidden="true" />
              </Link>
            )}
          </li>
        ))}
      </ul>
      <SampleAppDeploy />
      <Link
        to="/migrate"
        search={{ tab: 'adopt' }}
        className={buttonVariants({ size: 'sm', variant: 'outline' })}
      >
        {t('finish.bring')}
        <ArrowRightGlassIcon aria-hidden="true" />
      </Link>
      <ul
        aria-label={t('finish.actionsLabel')}
        className="flex flex-wrap items-center gap-x-4 gap-y-1"
      >
        {QUIET.map((item) => (
          <li key={item.key}>
            <Link
              to={item.to}
              search={item.search}
              className={buttonVariants({
                size: 'sm',
                variant: 'link',
                className: 'px-0',
              })}
            >
              {t(`finish.${item.key}`)}
            </Link>
          </li>
        ))}
      </ul>
      <section aria-label={t('finish.starterLabel')} className="space-y-2">
        <h3 className="text-xs font-medium text-muted-foreground">
          {t('finish.starterLabel')}
        </h3>
        <ul className="grid grid-cols-1 gap-2 sm:grid-cols-3">
          {STARTERS.map((id) => (
            <li key={id}>
              <Link
                to="/apps/new"
                search={{ deploy: '1', template: id }}
                className="flex h-full items-center gap-2 rounded-lg border border-border px-2.5 py-2 text-sm font-medium hover:bg-muted/50 focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none motion-reduce:transition-none"
              >
                <TemplateLogoTile id={id} name={t(`finish.starter.${id}`)} />
                <span
                  className="min-w-0 truncate"
                  title={t(`finish.starter.${id}`)}
                >
                  {t(`finish.starter.${id}`)}
                </span>
              </Link>
            </li>
          ))}
        </ul>
      </section>
    </div>
  )
}
