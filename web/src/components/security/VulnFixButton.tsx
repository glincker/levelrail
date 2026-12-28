import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  useOpenVulnFix,
  useVulnFixes,
  type VulnFix,
} from '../../queries/vulnFixes'

function FixRow({
  appName,
  deploymentId,
  fix,
}: {
  appName: string
  deploymentId: string
  fix: VulnFix
}) {
  const { t } = useTranslation('buildCenter')
  const open = useOpenVulnFix(appName)
  const pr = open.data?.pull_request
  return (
    <li className="flex flex-col gap-1">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="font-mono text-xs break-all">
          {fix.package} {fix.from} {'->'} {fix.to}
        </span>
        {pr ? (
          <a
            className="underline"
            href={pr.url}
            target="_blank"
            rel="noreferrer"
          >
            {t('vulnFix.opened', { number: pr.number })}
          </a>
        ) : (
          <Button
            size="sm"
            variant="outline"
            disabled={open.isPending}
            onClick={() => {
              open.mutate({
                deployment_id: deploymentId,
                package: fix.package,
                digest: fix.digest,
              })
            }}
          >
            {t('vulnFix.open')}
          </Button>
        )}
      </div>
      <pre className="overflow-auto rounded-md bg-muted p-2 font-mono text-xs">
        {fix.diff.map((l) => `${l.op} ${l.text}`).join('\n')}
      </pre>
      {fix.major_change ? (
        <p className="text-tone-warning">{t('vulnFix.major')}</p>
      ) : null}
      {fix.note ? <p className="text-muted-foreground">{fix.note}</p> : null}
      {open.isError ? (
        <p role="alert" className="text-tone-warning">
          {open.error.message}
        </p>
      ) : null}
    </li>
  )
}

// Offers a pull request for each vulnerable package the app declares itself.
export default function VulnFixButton({
  appName,
  deploymentId,
}: {
  appName: string
  deploymentId: string
}) {
  const { t } = useTranslation('buildCenter')
  const [show, setShow] = useState(false)
  const fixes = useVulnFixes(appName, deploymentId, show)
  return (
    <div className="flex flex-col gap-2 text-sm">
      <Button
        size="sm"
        variant="outline"
        className="self-start"
        aria-expanded={show}
        onClick={() => {
          setShow(!show)
        }}
      >
        {t('vulnFix.action')}
      </Button>
      {show ? (
        <>
          {fixes.isPending ? <p role="status">{t('vulnFix.loading')}</p> : null}
          {fixes.isError ? (
            <p role="alert" className="text-tone-warning">
              {fixes.error.message}
            </p>
          ) : null}
          {fixes.data && fixes.data.fixes.length === 0 ? (
            <p>{fixes.data.reason}</p>
          ) : null}
          <ul className="flex flex-col gap-3">
            {fixes.data?.fixes.map((f) => (
              <FixRow
                key={f.package}
                appName={appName}
                deploymentId={deploymentId}
                fix={f}
              />
            ))}
          </ul>
        </>
      ) : null}
    </div>
  )
}

// ref: 428493ea9347
