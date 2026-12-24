import { useId } from 'react'
import { ExternalLinkGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useOpenRepoFix, useRepoFix } from '../../queries/repoFix'
import type { RepoFix, RepoFixLine } from '../../types/repoFix'
import { useDeployDetailT } from './useDeployDetailT'

// Reasons worth a line on the page: the user can act on both.
const REASON_KEY: Partial<Record<string, string>> = {
  no_connection: 'repoFix.noConnection',
  file_has_secret: 'repoFix.hasSecret',
}

const LINE_CLASS: Partial<Record<string, string>> = {
  '+': 'bg-success/10 text-foreground',
  '-': 'bg-destructive/10 text-foreground',
}

// The exact file change that would fix this build, opened as a pull request
// only when the user asks for it.
export function RepoFixPanel({
  appName,
  deployId,
}: {
  appName: string
  deployId: string
}) {
  const { t } = useDeployDetailT()
  const headingId = useId()
  const { data } = useRepoFix(appName, deployId)
  if (!data) return null
  const reasonKey = REASON_KEY[data.reason ?? '']
  if (data.fixes.length === 0 && !reasonKey) return null

  return (
    <section
      aria-labelledby={headingId}
      className="mb-3 space-y-3 rounded-lg border border-border p-3 text-sm"
    >
      <h3 id={headingId} className="font-semibold text-foreground">
        {t('repoFix.title')}
      </h3>
      <p className="text-muted-foreground">
        {data.fixes.length === 0 && reasonKey
          ? t(reasonKey)
          : t('repoFix.intro', { repo: data.repo ?? '' })}
      </p>
      {data.fixes.map((fix) => (
        <FixRow
          key={fix.code}
          appName={appName}
          deployId={deployId}
          base={data.base ?? ''}
          fix={fix}
        />
      ))}
    </section>
  )
}

function FixRow({
  appName,
  deployId,
  base,
  fix,
}: {
  appName: string
  deployId: string
  base: string
  fix: RepoFix
}) {
  const { t } = useDeployDetailT()
  const open = useOpenRepoFix(appName, deployId)
  const pr = open.data?.pull_request

  return (
    <div className="space-y-2">
      <p className="break-all font-mono text-xs text-foreground">
        {fix.new_file ? t('repoFix.newFile', { path: fix.path }) : fix.path}
      </p>
      {fix.changed_since_deploy ? (
        <p className="text-xs text-muted-foreground">{t('repoFix.changed')}</p>
      ) : null}
      <Diff
        lines={fix.diff}
        label={t('repoFix.diffLabel', { path: fix.path })}
      />
      {fix.switch_build_type ? (
        <p className="text-xs text-muted-foreground">
          {t('repoFix.switchBuild')}
        </p>
      ) : null}
      <div role="status">
        {pr ? (
          <a
            href={pr.url}
            target="_blank"
            rel="noreferrer"
            className="inline-flex items-center gap-1 text-foreground underline underline-offset-2"
          >
            {t('repoFix.opened', { number: pr.number })}
            <ExternalLinkGlassIcon className="size-4" aria-hidden="true" />
          </a>
        ) : null}
      </div>
      {open.error ? (
        <p role="alert" className="break-words text-destructive">
          {open.error.message}
        </p>
      ) : null}
      {pr ? null : (
        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            size="sm"
            disabled={open.isPending}
            onClick={() => {
              open.mutate(fix)
            }}
          >
            {open.isPending ? t('repoFix.opening') : t('repoFix.open')}
          </Button>
          <span className="text-xs text-muted-foreground">
            {t('repoFix.target', { base: base || t('repoFix.defaultBranch') })}
          </span>
        </div>
      )}
    </div>
  )
}

function Diff({ lines, label }: { lines: RepoFixLine[]; label: string }) {
  return (
    <pre
      role="region"
      aria-label={label}
      tabIndex={0}
      className="max-h-80 overflow-auto rounded border border-border bg-muted/50 py-1 font-mono text-xs focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
    >
      {lines.map((l) => (
        <span
          key={`${l.op}${l.line}`}
          className={`block min-w-max px-2 ${LINE_CLASS[l.op] ?? 'text-muted-foreground'}`}
        >
          {`${l.op} ${l.text}`}
        </span>
      ))}
    </pre>
  )
}
