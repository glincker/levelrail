import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import {
  RefreshCwGlassIcon,
  RotateCcwGlassIcon,
  ScrollGlassIcon,
} from '@thesvg/ui-react'
import type { DeployAttempt } from '../types/deployAttempt'
import { failureActionFor, fixActionFor } from '../lib/failureActions'
import { recommendDeployAction } from '../lib/deployRecommendedAction'
import { releaseLabel } from '../lib/releaseLabel'
import { useRedeployApp } from '../hooks/useRedeployApp'
import { EnvContractFailure } from './env/EnvContractFailure'
import { DeployAiHelp } from './DeployAiHelp'
import { DeployFromCacheButton } from './DeployFromCacheButton'
import { HealthCheckFix } from './HealthCheckFix'
import { DeployWhyBody } from './DeployWhyPanel'
import { Button, buttonVariants } from '@/components/ui/button'
import { CodeBlock } from '@/components/ui/code-block'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'

// The expanded body of a failed deploy row. The cause itself stays in the row's
// one-line title, so it is never repeated here; the fix text appears once.
export function DeployAttemptFailure({
  appName,
  attempt,
  stageLabel,
  lastGood,
  onRollbackLastGood,
  rollbackBlocked = false,
}: {
  appName: string
  attempt: DeployAttempt
  stageLabel?: string
  lastGood?: DeployAttempt
  onRollbackLastGood?: () => void
  rollbackBlocked?: boolean
}) {
  const { t } = useTranslation('gitBuild')
  const { t: tc } = useTranslation('common')
  const tcu = useUntypedNamespaceT('common')
  const tr = (key: string) => tcu(`deployHistory.recommend.${key}`)
  const failure = attempt.failure
  const retry = useRedeployApp(appName, attempt.image, { rerunOf: attempt.id })
  const step = failure?.failing_step ?? stageLabel
  // A typed build-log hint is more specific than the class-level advice.
  const fix = failure?.fixes?.[0]?.hint || failure?.suggested_fix
  const moreFixes = (failure?.fixes ?? []).slice(1)
  const action = failure
    ? failureActionFor(failure.code, appName, failure.deploy_id)
    : null
  // The log link below already covers a fix that only points at the log.
  const fixLink = action && action.labelKey !== 'deployLog' ? action : null

  const recommended = recommendDeployAction({
    code: failure?.code,
    failingStep: failure?.failing_step ?? stageLabel?.toLowerCase(),
    hasLastGood: Boolean(lastGood && onRollbackLastGood),
  })
  const variantFor = (kind: typeof recommended) =>
    recommended === kind ? 'default' : 'outline'
  const logIsPrimary = recommended === 'buildLog' || recommended === 'logs'
  const logLink = (
    <Link
      to="/apps/$name/deploys/$deployId/logs"
      params={{ name: appName, deployId: attempt.id }}
      className={buttonVariants({
        size: 'xs',
        variant: logIsPrimary ? 'default' : 'outline',
      })}
    >
      <ScrollGlassIcon size="1.4em" aria-hidden="true" />
      {tc('deployHistory.failedLog')}
    </Link>
  )
  const retryButton = (
    <Button
      type="button"
      variant={variantFor('retry')}
      size="xs"
      disabled={retry.isPending}
      onClick={retry.redeploy}
    >
      <RefreshCwGlassIcon size="1.4em" aria-hidden="true" />
      {t('failureActions.retry')}
    </Button>
  )
  const rollbackButton =
    lastGood && onRollbackLastGood ? (
      <Button
        type="button"
        variant={variantFor('rollback')}
        size="xs"
        disabled={rollbackBlocked}
        onClick={onRollbackLastGood}
      >
        <RotateCcwGlassIcon size="1.4em" aria-hidden="true" />
        {tc('deployHistory.rollbackLastGood', {
          target: releaseLabel(lastGood),
        })}
      </Button>
    ) : null

  return (
    <div className="space-y-2 text-sm">
      {step ? (
        <p className="text-xs text-muted-foreground">
          {t('failureDetails.failedAt', { step })}
        </p>
      ) : null}
      <Tabs defaultValue="fix">
        <TabsList variant="line" aria-label={tc('deployHistory.failureTabs')}>
          <TabsTrigger value="fix">{tc('deployHistory.tabs.fix')}</TabsTrigger>
          {failure?.log_excerpt ? (
            <TabsTrigger value="excerpt">
              {tc('deployHistory.tabs.excerpt')}
            </TabsTrigger>
          ) : null}
          <TabsTrigger value="why">{tc('deployHistory.tabs.why')}</TabsTrigger>
        </TabsList>
        <TabsContent value="fix" className="space-y-1.5 pt-1">
          <p className="text-muted-foreground">
            {fix ?? tc('deployHistory.noFix')}
            {failure?.docs_url ? (
              <>
                {' '}
                <a
                  href={failure.docs_url}
                  target="_blank"
                  rel="noreferrer"
                  className="underline hover:text-foreground"
                >
                  {t('failureDetails.docs')}
                </a>
              </>
            ) : null}
          </p>
          {moreFixes.length > 0 ? (
            <ul
              aria-label={t('failureActions.matchedFixes')}
              className="space-y-1 text-xs text-muted-foreground"
            >
              {moreFixes.map((f) => {
                const link = fixActionFor(f.target, appName)
                return (
                  <li key={`${f.code}-${f.kind}`}>
                    {f.hint}
                    {link ? (
                      <>
                        {' '}
                        <a
                          href={link.href}
                          className="underline underline-offset-2 hover:text-foreground"
                        >
                          {t(`failureActions.${link.labelKey}`)}
                        </a>
                      </>
                    ) : null}
                  </li>
                )
              })}
            </ul>
          ) : null}
        </TabsContent>
        {failure?.log_excerpt ? (
          <TabsContent value="excerpt" className="pt-1">
            <CodeBlock
              code={failure.log_excerpt}
              label={t('failureDetails.excerpt')}
              wrap
              wrapToggle={false}
              maxHeight="sm"
            />
          </TabsContent>
        ) : null}
        <TabsContent value="why" className="pt-1 text-xs">
          <DeployWhyBody
            appName={appName}
            deployId={attempt.id}
            enabled
            showRawLink={false}
          />
        </TabsContent>
      </Tabs>
      <EnvContractFailure
        appName={appName}
        code={failure?.code}
        message={attempt.error ?? failure?.cause}
      />
      <p className="text-xs text-muted-foreground">
        <span className="font-medium text-foreground">{tr('recommended')}</span>{' '}
        {tr(`reason.${recommended}`)}
      </p>
      <HealthCheckFix
        code={failure?.code}
        appName={appName}
        deployId={attempt.id}
      />
      <div className="flex flex-wrap items-center gap-2">
        {recommended === 'rollback' && rollbackButton}
        {recommended === 'retry' && retryButton}
        {logIsPrimary ? logLink : null}
        {logIsPrimary ? null : logLink}
        {fixLink ? (
          <a
            href={fixLink.href}
            className={buttonVariants({ size: 'xs', variant: 'outline' })}
          >
            {t(`failureActions.${fixLink.labelKey}`)}
          </a>
        ) : null}
        <DeployAiHelp
          appName={appName}
          deployId={attempt.id}
          failure={failure}
          className="contents"
        />
        {recommended !== 'retry' && retryButton}
        {recommended !== 'rollback' && rollbackButton}
        {failure?.code === 'git_host_unreachable' ? (
          <DeployFromCacheButton appName={appName} />
        ) : null}
      </div>
    </div>
  )
}
