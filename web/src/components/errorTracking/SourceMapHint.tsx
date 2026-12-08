import { useTranslation } from 'react-i18next'
import { CommandBlock } from '@/components/ui/code-block'
import { useBrand } from '@/hooks/useBrand'
import { cliCommand } from '../../lib/cliCommand'
import { shellQuote } from '../../lib/cliCommands'

// The release comes from whoever holds the DSN, so one with control characters is never put in a command.
const UNPRINTABLE = /\p{Cc}/u

/** SourceMapHint says how to make a minified stack readable. */
export function SourceMapHint({
  app,
  release,
  files,
}: {
  app: string
  release?: string
  files: string[]
}) {
  const { t } = useTranslation('errors')
  const brand = useBrand()
  const usable = release && !UNPRINTABLE.test(release) ? release : null
  return (
    <div className="space-y-1.5">
      <p className="text-xs text-muted-foreground">
        {usable
          ? t('detail.noSourceMap', { files: files.join(', ') })
          : t('detail.noRelease')}
      </p>
      {usable ? (
        <CommandBlock
          wrap
          code={cliCommand(
            brand,
            `apps errors sourcemaps upload ${shellQuote(app)} ./dist --release ${shellQuote(usable)}`,
          )}
        />
      ) : null}
    </div>
  )
}

// ref: 31e656beb4cd
