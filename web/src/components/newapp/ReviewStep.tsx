import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  DatabaseGlassIcon,
  GitBranchGlassIcon,
  GlobeGlassIcon,
  KeyGlassIcon,
  PlusGlassIcon,
  RocketGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button, buttonVariants } from '@/components/ui/button'
import type { ImportAnalysis } from '../../queries/importAnalyze'
import {
  missingRequiredEnv,
  plannedChanges,
  type ApplyStep,
  type ChangeKind,
  type NewAppEdits,
} from '../../lib/newApp'
import { CreateProjectSelect } from '../projects/CreateProjectSelect'
import { dnsLabel } from '../templateDomainDefaults'
import { PLATFORM_ANCHORS } from '../../lib/platformSettingsIndex'
import { useAccessSetup } from '../../queries/accessSetup'

const KIND_ICON: Record<ChangeKind, typeof PlusGlassIcon> = {
  app: RocketGlassIcon,
  source: GitBranchGlassIcon,
  database: DatabaseGlassIcon,
  domain: GlobeGlassIcon,
  env: KeyGlassIcon,
}

/**
 * Step 3, "Review and deploy": a plain summary, a diff-like list of what
 * will be created, and one Deploy button.
 */
export function ReviewStep({
  analysis,
  edits,
  deploying,
  blocked = false,
  failure,
  onBack,
  onDeploy,
  onProject,
}: {
  analysis: ImportAnalysis
  edits: NewAppEdits
  deploying: boolean
  /** Holds Deploy while the linked server is still resolving. */
  blocked?: boolean
  failure: {
    step: ApplyStep
    message: string
    appCreated: boolean
    code?: string
  } | null
  onBack: () => void
  onDeploy: () => void
  onProject: (projectId: string) => void
}) {
  const { t } = useTranslation('newApp')
  const changes = plannedChanges(analysis, edits)
  const missing = missingRequiredEnv(analysis, edits)
  const dbCount = edits.databases.filter((d) => d.enabled).length
  const { t: tAddress } = useTranslation('reviewAddress')
  const access = useAccessSetup()
  const base = access.data?.current.apps_base_domain.trim() ?? ''
  const label = dnsLabel(edits.name)
  // The server names an app without a domain itself, so never claim it gets none.
  const autoHost = !edits.domain && base && label ? `${label}.${base}` : ''

  return (
    <div className="space-y-4">
      <p className="text-sm text-foreground">
        {t('review.summary', {
          name: edits.name,
          framework: analysis.stack.framework ?? analysis.stack.runtime,
          databases: dbCount,
          domain: edits.domain || autoHost || tAddress('pending'),
        })}
      </p>
      {edits.domain ? null : (
        <p className="text-sm text-muted-foreground">
          {autoHost ? tAddress('auto') : tAddress('unknown')}{' '}
          <Link
            to="/settings/platform/addresses"
            hash={PLATFORM_ANCHORS.appsBaseDomain}
            className={buttonVariants({ variant: 'outline', size: 'sm' })}
          >
            {tAddress('set')}
          </Link>
        </p>
      )}

      <ul
        className="divide-y divide-border rounded-md border border-border"
        aria-label={t('review.changesLabel')}
      >
        {changes.map((c) => {
          const Icon = KIND_ICON[c.kind]
          return (
            <li key={c.id} className="flex items-start gap-3 px-3 py-2">
              <PlusGlassIcon
                className="mt-0.5 size-5 shrink-0 text-tone-success"
                aria-label={t('review.willCreate')}
              />
              <Icon
                className="mt-0.5 size-5 shrink-0 text-muted-foreground"
                aria-hidden="true"
              />
              <span className="min-w-0 text-sm">
                <span className="font-medium break-all">{c.label}</span>
                {c.detail ? (
                  <span className="block text-xs text-muted-foreground">
                    {t(`review.kinds.${c.kind}`)}: {c.detail}
                  </span>
                ) : (
                  <span className="block text-xs text-muted-foreground">
                    {t(`review.kinds.${c.kind}`)}
                  </span>
                )}
              </span>
            </li>
          )
        })}
      </ul>

      <CreateProjectSelect
        id="new-app-project"
        value={edits.projectId}
        onChange={onProject}
      />

      {missing.length > 0 ? (
        <Alert
          variant="destructive"
          ref={(el: HTMLDivElement | null) => {
            el?.scrollIntoView?.({ block: 'nearest' })
          }}
        >
          <AlertTitle>{t('review.missingTitle')}</AlertTitle>
          <AlertDescription>
            {t('review.missingBody', { keys: missing.join(', ') })}
            <span className="mt-2 flex">
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => {
                  const first = missing[0]
                  onBack()
                  // Wait for the findings step to mount before focusing its field.
                  requestAnimationFrame(() => {
                    document.getElementById(`env-${first}`)?.focus()
                  })
                }}
              >
                {t('review.fix')}
              </Button>
            </span>
          </AlertDescription>
        </Alert>
      ) : null}

      {failure ? (
        <Alert variant="destructive">
          <AlertTitle>
            {t(`review.failed.${failure.step}`, {
              defaultValue: t('review.failed.generic'),
            })}
          </AlertTitle>
          <AlertDescription>
            {failure.message}{' '}
            {failure.appCreated ? t('review.failedResume') : null}
            <span className="mt-2 flex flex-wrap gap-2">
              {failure.code === 'node_capacity_critical' ? (
                <Link
                  to="/settings/cleanup"
                  className={buttonVariants({ variant: 'outline', size: 'sm' })}
                >
                  {t('review.freeDisk')}
                </Link>
              ) : null}
              {failure.appCreated ? (
                <Link
                  to="/apps/$name"
                  params={{ name: edits.name }}
                  className={buttonVariants({ variant: 'outline', size: 'sm' })}
                >
                  {t('review.openApp')}
                </Link>
              ) : null}
            </span>
          </AlertDescription>
        </Alert>
      ) : null}

      <div className="flex flex-wrap justify-between gap-2">
        <Button
          type="button"
          variant="outline"
          disabled={deploying}
          onClick={onBack}
        >
          {t('nav.back')}
        </Button>
        <Button
          type="button"
          disabled={deploying || blocked || missing.length > 0}
          onClick={onDeploy}
        >
          <RocketGlassIcon size="1.4em" />
          {deploying ? t('review.deploying') : t('review.deploy')}
        </Button>
      </div>
    </div>
  )
}
