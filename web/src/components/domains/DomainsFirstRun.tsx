import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  GlobeGlassIcon,
  PlusGlassIcon,
  RocketGlassIcon,
  ShieldCheckGlassIcon,
} from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { CodeBlock } from '@/components/ui/code-block'
import { GlassTile } from '@/components/ui/glass-tile'
import { PageHero } from '@/components/ui/page-hero'
import { Summary } from '@/components/ui/summary'
import { useBrand } from '@/hooks/useBrand'
import { cliCommand } from '../../lib/cliCommand'
import { firstRunSteps, type FirstRunStepId } from '../../lib/domainsFirstRun'

const DOMAINS_CLI_ARGS = 'domains add web app.example.com'

const STEP_ICON: Record<FirstRunStepId, typeof GlobeGlassIcon> = {
  deploy: RocketGlassIcon,
  domain: GlobeGlassIcon,
  https: ShieldCheckGlassIcon,
}

// Shown only while no domain exists: one hero with the three steps.
export function DomainsFirstRun({
  appCount,
  domainCount,
  httpsOff,
  onAdd,
  heading,
  domainAction,
}: {
  appCount: number
  domainCount: number
  httpsOff: boolean | undefined
  onAdd: () => void
  heading?: ReactNode
  /** Replaces the plain Add domain link with the page's attach dialog. */
  domainAction?: ReactNode
}) {
  const { t } = useTranslation('domains')
  const { t: tu } = useTranslation('uiShared')
  const brand = useBrand()
  const steps = firstRunSteps({ appCount, domainCount, httpsOff })

  const action = (id: FirstRunStepId, done: boolean) => {
    if (id === 'domain') {
      return (
        domainAction ?? (
          <Button
            type="button"
            size="sm"
            variant="link"
            disabled={appCount === 0}
            onClick={onAdd}
            className="w-fit px-0"
          >
            <PlusGlassIcon size="1.4em" />
            {t('firstRun.domain.action')}
          </Button>
        )
      )
    }
    if (done) return null
    return (
      <Link
        to={id === 'deploy' ? '/apps/new' : '/settings/platform/https'}
        className={buttonVariants({
          size: 'sm',
          variant: 'outline',
          className: 'w-fit',
        })}
      >
        {id === 'deploy'
          ? t('page.empty.noAppsAction')
          : t('statusBar.enableHttps')}
      </Link>
    )
  }

  return (
    <PageHero>
      <div className="space-y-4">
        {heading}
        <ol
          aria-label={t('firstRun.label')}
          className="flex flex-col gap-4 @3xl/hero:flex-row"
        >
          {steps.map((step) => {
            const Icon = step.done ? CircleCheckGlassIcon : STEP_ICON[step.id]
            return (
              <li
                key={step.id}
                aria-current={step.current ? 'step' : undefined}
                className="flex min-w-0 flex-1 items-start gap-3"
              >
                <GlassTile
                  tone={
                    step.done ? 'success' : step.current ? 'accent' : 'muted'
                  }
                >
                  <Icon />
                </GlassTile>
                <div className="min-w-0 flex-1 space-y-1">
                  <h2 className="text-sm font-medium text-foreground">
                    {t(`firstRun.${step.id}.title`)}
                    {step.done ? (
                      <span className="sr-only">{`, ${t('firstRun.done')}`}</span>
                    ) : null}
                  </h2>
                  <p className="text-xs text-muted-foreground">
                    {t(step.bodyKey)}
                  </p>
                  {action(step.id, step.done)}
                </div>
              </li>
            )
          })}
        </ol>
        <details className="text-xs">
          <Summary className="text-muted-foreground select-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-state-accent focus-visible:outline-none">
            {tu('guidedEmpty.viaCli')}
          </Summary>
          <CodeBlock
            className="mt-2 w-full max-w-xl text-left"
            code={cliCommand(brand, DOMAINS_CLI_ARGS)}
            language="bash"
            label={tu('guidedEmpty.cliLabel')}
          />
        </details>
      </div>
    </PageHero>
  )
}
