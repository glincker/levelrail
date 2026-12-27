import { TruncatedText } from '@/components/ui/TruncatedText'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
import { copyText } from '@/lib/clipboard'
import type { BuildRow } from '../../queries/buildCenter'

// The reason a build failed, readable by tap and keyboard, not only on hover.
export function BuildWhy({ row }: { row: BuildRow }) {
  const { t } = useTranslation('buildCenter')
  const error = row.status === 'failed' ? row.error : undefined
  if (!row.hint && !error) return null
  const title = row.hint?.title ?? t('why.action')

  return (
    <Popover>
      <PopoverTrigger
        render={
          <Button
            type="button"
            variant="link"
            size="sm"
            className="h-auto max-w-full p-0 text-xs text-tone-warning"
          />
        }
      >
        <TruncatedText text={title} />
      </PopoverTrigger>
      <PopoverContent align="end" className="w-80 max-w-[90vw] gap-2">
        <PopoverTitle>{title}</PopoverTitle>
        {row.hint ? (
          <p className="text-sm text-muted-foreground">
            {row.hint.explanation}
          </p>
        ) : null}
        {row.hint?.suggestion ? (
          <p className="text-sm">{row.hint.suggestion}</p>
        ) : null}
        {error ? (
          <>
            <pre className="max-h-40 overflow-auto rounded-md bg-muted p-2 font-mono text-xs break-words whitespace-pre-wrap">
              {error}
            </pre>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="self-start"
              onClick={() => {
                void copyText(error, undefined, { title: t('why.copied') })
              }}
            >
              {t('why.copy')}
            </Button>
          </>
        ) : null}
      </PopoverContent>
    </Popover>
  )
}

// ref: cf8476701b37
