import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useBuildLogDiff } from '../../queries/buildLogDiff'

function Lines({ title, lines }: { title: string; lines: string[] }) {
  if (lines.length === 0) return null
  return (
    <div className="flex flex-col gap-1">
      <h4 className="text-xs font-medium">{title}</h4>
      <pre className="max-h-48 overflow-auto rounded-md bg-muted p-2 font-mono text-xs break-words whitespace-pre-wrap">
        {lines.join('\n')}
      </pre>
    </div>
  )
}

// Shown on a failed build: what it printed that the last good one did not.
export default function BuildLogDiff({
  appName,
  buildId,
}: {
  appName: string
  buildId: string
}) {
  const { t } = useTranslation('buildCenter')
  const [open, setOpen] = useState(false)
  const diff = useBuildLogDiff(appName, buildId, open)
  const d = diff.data

  return (
    <div className="flex flex-col gap-2">
      <Button
        variant="outline"
        size="sm"
        className="self-start"
        aria-expanded={open}
        onClick={() => {
          setOpen(!open)
        }}
      >
        {t('logDiff.action')}
      </Button>
      {open ? (
        <div className="flex flex-col gap-3 rounded-lg border p-3 text-sm">
          {diff.isPending ? <p role="status">{t('logDiff.loading')}</p> : null}
          {diff.isError ? (
            <p role="alert" className="text-tone-warning">
              {diff.error.message}
            </p>
          ) : null}
          {d ? (
            <>
              <p>
                {d.identical
                  ? t('logDiff.identical', { id: d.against_id })
                  : t('logDiff.summary', {
                      id: d.against_id,
                      added: d.new_lines,
                      missing: d.missing_lines,
                    })}
              </p>
              {d.first_divergent_stage ? (
                <p>
                  {t('logDiff.stage', {
                    stage: d.first_divergent_stage.stage,
                  })}
                </p>
              ) : null}
              {d.first_divergence ? (
                <Lines
                  title={t('logDiff.firstLine', {
                    line: d.first_divergence.line,
                  })}
                  lines={[
                    ...d.first_divergence.context,
                    `> ${d.first_divergence.text}`,
                  ]}
                />
              ) : null}
              <Lines
                title={t('logDiff.packages')}
                lines={d.changed_packages.map(
                  (p) => `${p.name}: ${p.before ?? '-'} -> ${p.after ?? '-'}`,
                )}
              />
              <Lines title={t('logDiff.errors')} lines={d.new_errors} />
              <Lines title={t('logDiff.warnings')} lines={d.new_warnings} />
            </>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}

// ref: a30adda604c8
