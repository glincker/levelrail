import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { InlineDisclosure } from '@/components/ui/inline-disclosure'
import { splitSentence } from '@/lib/splitSentence'
import { cn } from '@/lib/utils'

/** BriefText shows the first sentence of long help and keeps the rest behind a reveal. */
export function BriefText({
  text,
  prefix,
  className,
}: {
  text: string
  prefix?: ReactNode
  className?: string
}) {
  const { t } = useTranslation('common')
  const { lead, rest } = splitSentence(text)
  return (
    <div className={cn('space-y-1 text-sm text-muted-foreground', className)}>
      <p>
        {prefix}
        {lead}
      </p>
      {rest ? (
        <InlineDisclosure summary={t('foundation.banner.details')}>
          <p>{rest}</p>
        </InlineDisclosure>
      ) : null}
    </div>
  )
}
