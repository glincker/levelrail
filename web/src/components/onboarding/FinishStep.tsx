import { Link } from '@tanstack/react-router'
import { ArrowRightGlassIcon } from '@thesvg/ui-react'
import { buttonVariants } from '@/components/ui/button'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { TemplateLogoTile } from '../TemplateLogoTile'
import { SampleAppDeploy } from './SampleAppDeploy'

const NEXT = [{ key: 'guide', to: '/get-started' }] as const

const CONNECT = [
  { key: 'source', to: '/settings/github-app', search: undefined },
  { key: 'database', to: '/databases', search: { create: '1' } },
  { key: 'agent', to: '/settings/agents', search: undefined },
] as const

// Catalog ids: a static site, a database and one popular app.
const STARTERS = ['nginx', 'postgres', 'gitea'] as const

/** FinishStep offers real first actions, next places and starter template tiles. */
export function FinishStep() {
  const t = useUntypedNamespaceT('onboarding')
  return (
    <div className="space-y-3">
      <SampleAppDeploy />
      <ul
        aria-label={t('finish.actionsLabel')}
        className="flex flex-wrap items-center gap-2"
      >
        {CONNECT.map((item) => (
          <li key={item.key}>
            <Link
              to={item.to}
              search={item.search}
              className={buttonVariants({ size: 'sm', variant: 'outline' })}
            >
              {t(`finish.${item.key}`)}
              <ArrowRightGlassIcon aria-hidden="true" />
            </Link>
          </li>
        ))}
      </ul>
      <ul className="space-y-2">
        {NEXT.map((item) => (
          <li
            key={item.key}
            className="flex items-center justify-between gap-3 rounded-lg border border-border px-3 py-2.5"
          >
            <span className="min-w-0 text-sm">{t(`finish.${item.key}`)}</span>
            <Link
              to={item.to}
              className={buttonVariants({ size: 'sm', variant: 'outline' })}
            >
              {t('finish.open')}
              <ArrowRightGlassIcon aria-hidden="true" />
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
