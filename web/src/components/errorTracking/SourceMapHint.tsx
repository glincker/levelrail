import { useTranslation } from 'react-i18next'
import { CommandBlock } from '@/components/ui/code-block'
import { useBrand } from '@/hooks/useBrand'
import { cliCommand } from '../../lib/cliCommand'
import { sourceMapUploadArgs, usableRelease } from '../../lib/sourceMaps'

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
  const usable = usableRelease(release)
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
          code={cliCommand(brand, sourceMapUploadArgs(app, usable))}
        />
      ) : null}
    </div>
  )
}

// ref: 31e656beb4cd
