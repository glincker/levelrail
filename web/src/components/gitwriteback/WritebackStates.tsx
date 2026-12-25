import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  ExternalLinkGlassIcon,
  ShieldAlertGlassIcon,
} from '@thesvg/ui-react'
import { Alert } from '@/components/ui/alert'
import { buttonVariants } from '@/components/ui/button'
import { BrandIcon } from '@/components/BrandIcon'
import { HelpLink } from '@/components/HelpLink'
import { WRITEBACK_BRAND, type WritebackFailure } from '@/lib/gitWriteback'
import type {
  WritebackCommitResult,
  WritebackSource,
} from '@/queries/gitWriteback'

// Hosts whose tokens are often created for cloning only.
const SCOPE_KEY: Partial<Record<WritebackSource['provider'], string>> = {
  bitbucket: 'scopes.bitbucket',
  azure_devops: 'scopes.azureDevops',
}

const LINK = buttonVariants({ variant: 'outline', size: 'sm' })

// A 409: the credential cannot write. Names the fix for that host.
export function NeedsAppCard({
  provider,
  message,
}: Readonly<{ provider: WritebackSource['provider']; message: string }>) {
  const { t } = useTranslation('gitWriteback', { keyPrefix: 'needsApp' })
  const scopeKey = SCOPE_KEY[provider]
  if (provider !== 'github') {
    return (
      <Alert variant="warning" data-testid="writeback-needs-app">
        <BrandIcon name={WRITEBACK_BRAND[provider]} className="size-4" />
        <div className="space-y-2">
          <p className="font-medium">{t('connectionTitle')}</p>
          <p className="text-muted-foreground">{message}</p>
          {scopeKey ? (
            <p className="text-muted-foreground">{t(scopeKey)}</p>
          ) : null}
          <div className="flex flex-wrap items-center gap-2">
            <Link to="/settings/git-connections" className={LINK}>
              {t('connections')}
            </Link>
            <HelpLink
              path="/git-writeback"
              label={t('docs')}
              variant="inline"
            />
          </div>
        </div>
      </Alert>
    )
  }
  return (
    <Alert variant="warning" data-testid="writeback-needs-app">
      <BrandIcon name="github" className="size-4" />
      <div className="space-y-2">
        <p className="font-medium">{t('title')}</p>
        <p className="text-muted-foreground">{t('body')}</p>
        <p className="text-muted-foreground">{t('deployKey')}</p>
        <div className="flex flex-wrap items-center gap-2">
          <Link to="/settings/github-app" className={LINK}>
            {t('settings')}
          </Link>
          <HelpLink path="/git-writeback" label={t('docs')} variant="inline" />
        </div>
      </div>
    </Alert>
  )
}

// A 422: names each refusal and each secret scan hit by location, never by value.
export function RefusedCard({
  failure,
}: Readonly<{ failure: Extract<WritebackFailure, { kind: 'refused' }> }>) {
  const { t } = useTranslation('gitWriteback', { keyPrefix: 'refused' })
  return (
    <Alert variant="danger" data-testid="writeback-refused">
      <ShieldAlertGlassIcon aria-hidden="true" />
      <div className="space-y-2">
        <p className="font-medium">{t('title')}</p>
        <ul className="list-disc space-y-0.5 pl-4">
          {failure.refusals.map((r, i) => (
            <li key={`${r.code}-${r.path ?? ''}-${i}`}>
              {t(`codes.${r.code}`, {
                defaultValue: r.message ?? r.detail ?? r.code,
              })}
              {r.path ? <code className="ml-1 text-xs">{r.path}</code> : null}
            </li>
          ))}
        </ul>
        {failure.findings.length > 0 ? (
          <div>
            <p className="font-medium">{t('findings')}</p>
            <ul className="list-disc pl-4">
              {failure.findings.map((f) => (
                <li key={f.fingerprint}>
                  {t('findingLine', {
                    path: f.path,
                    line: f.line,
                    rule: f.rule_id,
                  })}
                </li>
              ))}
            </ul>
            <p className="text-muted-foreground">{t('findingsNote')}</p>
          </div>
        ) : null}
      </div>
    </Alert>
  )
}

export function HeldCard() {
  const { t } = useTranslation('gitWriteback', { keyPrefix: 'held' })
  return (
    <Alert variant="info" data-testid="writeback-held">
      <div className="space-y-2">
        <p className="font-medium">{t('title')}</p>
        <p className="text-muted-foreground">{t('body')}</p>
        <Link to="/approvals" className={LINK}>
          {t('link')}
        </Link>
      </div>
    </Alert>
  )
}

export function ResultCard({
  result,
  onAnother,
}: Readonly<{ result: WritebackCommitResult; onAnother: () => void }>) {
  const { t } = useTranslation('gitWriteback', { keyPrefix: 'result' })
  const pr = result.pull_request
  return (
    <Alert variant="success" data-testid="writeback-result">
      <CircleCheckGlassIcon aria-hidden="true" />
      <div className="space-y-2">
        <p className="font-medium">{t('title', { branch: result.branch })}</p>
        <div className="flex flex-wrap items-center gap-2">
          <a
            href={result.commit_url}
            target="_blank"
            rel="noreferrer"
            className={LINK}
          >
            {t('commit')}
            <ExternalLinkGlassIcon aria-hidden="true" />
          </a>
          {pr ? (
            <a href={pr.url} target="_blank" rel="noreferrer" className={LINK}>
              {t('pr', { number: pr.number })}
              <ExternalLinkGlassIcon aria-hidden="true" />
            </a>
          ) : null}
          <button
            type="button"
            onClick={onAnother}
            className="text-sm underline underline-offset-2"
          >
            {t('another')}
          </button>
        </div>
      </div>
    </Alert>
  )
}
