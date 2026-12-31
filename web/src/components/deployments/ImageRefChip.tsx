import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  CopyGlassIcon,
  FingerprintPatternGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useCopyToClipboard } from '../../hooks/useCopyToClipboard'
import type { Deployment } from '../../types/deployment'
import { pinnedRef } from '../../lib/deploymentPresentation'
import { shortDigest } from '../../lib/imageDigest'
import { TruncatedText } from '@/components/ui/TruncatedText'

/** Shows the image by digest. The copy button only ever copies a verified `repo@sha256` ref, never a tag. */
export function ImageRefChip({ d }: { d: Deployment }) {
  const { t } = useTranslation('panelCopy')
  const { copied, copy } = useCopyToClipboard()
  const ref = pinnedRef(d)
  return (
    <div className="flex flex-col gap-1">
      <div className="flex items-center gap-2">
        <span
          className="inline-flex min-w-0 items-center gap-1.5 rounded-md border border-border bg-muted/40 px-2 py-1 font-mono text-xs"
          title={ref || d.image}
        >
          <FingerprintPatternGlassIcon
            className="size-5 shrink-0"
            aria-hidden="true"
          />
          <TruncatedText
            as="span"
            text={
              ref
                ? `${ref.split('@')[0]}@sha256:${shortDigest(d.image_digest)}`
                : d.image
            }
            className="truncate"
          />
        </span>
        <Button
          variant="outline"
          size="xs"
          disabled={!ref}
          aria-label={ref ? t('image.copyLabel') : t('image.noDigest')}
          title={ref ? undefined : t('image.noDigest')}
          onClick={() => {
            copy(ref)
          }}
        >
          {copied ? (
            <CheckGlassIcon size="1.4em" aria-hidden="true" />
          ) : (
            <CopyGlassIcon size="1.4em" aria-hidden="true" />
          )}
          {copied ? t('image.copied') : t('image.copy')}
        </Button>
      </div>
      {!ref && (
        <p className="text-xs text-muted-foreground">{t('image.tagOnly')}</p>
      )}
      {d.rollout_state === 'mismatch' && (
        <p className="text-xs text-tone-danger">{t('image.mismatch')}</p>
      )}
    </div>
  )
}
