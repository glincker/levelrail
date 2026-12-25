import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Field, FieldHint, FieldLabel } from '@/components/ui/field'
import { Textarea } from '@/components/ui/textarea'
import { formatBytes } from '../../lib/format'
import { useVolumeExcludeCheck } from '../../queries/volumeRestorePreview'
import { parseExcludes } from './volumeExcludes'

/** Edits the paths a volume's backups leave out, one per line, and measures them on request. */
export function VolumeExcludesField({
  app,
  volume,
  value,
  onChange,
}: {
  app: string
  volume: string
  value: string
  onChange: (next: string) => void
}) {
  const { t } = useTranslation('backups')
  const [asked, setAsked] = useState<string[] | null>(null)
  const check = useVolumeExcludeCheck(app, volume, asked)
  const paths = parseExcludes(value)
  // A result for an older list would mislead, so it hides as soon as the text changes.
  const current = asked !== null && asked.join('\n') === paths.join('\n')

  return (
    <Field>
      <FieldLabel htmlFor="policy-excludes">{t('policy.excludes')}</FieldLabel>
      <Textarea
        id="policy-excludes"
        className="font-mono"
        rows={3}
        spellCheck={false}
        autoComplete="off"
        placeholder={'cache\nlogs/*.log'}
        value={value}
        onChange={(e) => {
          onChange(e.target.value)
        }}
      />
      <FieldHint>{t('policy.excludesHint')}</FieldHint>
      <div>
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={paths.length === 0 || (current && check.isFetching)}
          onClick={() => {
            if (current) void check.refetch()
            else setAsked(paths)
          }}
        >
          {current && check.isFetching
            ? t('policy.excludesChecking')
            : t('policy.excludesCheck')}
        </Button>
      </div>
      {current && check.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {check.error.message}
        </p>
      ) : null}
      {current && check.data ? (
        <div role="status" className="space-y-1 text-xs">
          <p>
            {t('policy.excludesResult', {
              size: formatBytes(check.data.excluded.bytes),
              total: formatBytes(check.data.total.bytes),
            })}
          </p>
          <ul className="space-y-1">
            {(check.data.rules ?? []).map((r) => (
              <li key={r.path} className="flex justify-between gap-2">
                <span className="min-w-0 font-mono break-all">{r.path}</span>
                <span
                  className={
                    r.files === 0
                      ? 'shrink-0 text-tone-warning'
                      : 'shrink-0 text-muted-foreground tabular-nums'
                  }
                >
                  {r.files === 0
                    ? t('policy.excludesNoMatch')
                    : t('policy.excludesFiles', {
                        count: r.files,
                        size: formatBytes(r.bytes),
                      })}
                </span>
              </li>
            ))}
          </ul>
        </div>
      ) : null}
    </Field>
  )
}

// ref: 4d126b8fe8a5
