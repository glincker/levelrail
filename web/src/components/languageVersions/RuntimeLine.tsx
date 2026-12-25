import { useTranslation } from 'react-i18next'
import { TruncatedText } from '@/components/ui/TruncatedText'
import type { LanguageRuntime } from '../../queries/languageVersions'
import { ProductMark } from './ProductMark'

const TONE = {
  expired: 'font-medium text-destructive',
  ending: 'font-medium text-tone-warning',
  unknown: 'text-muted-foreground',
  supported: 'text-muted-foreground',
} as const

export function RuntimeLine({ runtime }: { runtime: LanguageRuntime }) {
  const { t } = useTranslation('languageVersions')
  return (
    <li className="flex items-start gap-2">
      <ProductMark product={runtime.product} />
      <div className="min-w-0">
        <p className="font-mono text-xs">
          {runtime.name} {runtime.cycle}
        </p>
        <p className={TONE[runtime.status]}>
          {t(
            runtime.at_least && runtime.status !== 'unknown'
              ? 'status.atLeast'
              : `status.${runtime.status}`,
            { date: runtime.ends_on ?? '' },
          )}
        </p>
        <TruncatedText
          text={t(`source.${runtime.source}`, { where: runtime.where })}
          className="text-xs text-muted-foreground"
        />
      </div>
    </li>
  )
}

// ref: 74fb078f7382
