import type { ComponentProps } from 'react'
import { useTranslation } from 'react-i18next'
import { CheckGlassIcon, CopyGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useCopyToClipboard } from '@/hooks/useCopyToClipboard'
import { cn } from '@/lib/utils'

const FACE =
  'col-start-1 row-start-1 transition duration-200 motion-reduce:transition-none'

/** Copy glyph that turns into a check; decorative, the copy toast is the announcement. */
export function CopyStateIcon({
  copied,
  size = '1.4em',
}: {
  copied: boolean
  size?: string
}) {
  return (
    <span
      aria-hidden="true"
      data-copied={copied}
      className="inline-grid shrink-0 place-items-center"
    >
      <CopyGlassIcon
        size={size}
        className={cn(FACE, copied && 'scale-50 opacity-0')}
      />
      <CheckGlassIcon
        size={size}
        className={cn(
          FACE,
          'text-tone-success',
          !copied && 'scale-50 opacity-0',
        )}
      />
    </span>
  )
}

/** Button that copies `value`, works over plain HTTP and confirms. Without children it is icon only and needs aria-label. */
export function CopyButton({
  value,
  title,
  children,
  onClick,
  ...props
}: ComponentProps<typeof Button> & { value: string; title?: string }) {
  const { t } = useTranslation('common')
  const { copied, copy } = useCopyToClipboard()
  return (
    <Button
      type="button"
      variant="outline"
      size={children ? 'sm' : 'icon-sm'}
      aria-label={children ? undefined : t('codeBlock.copy')}
      title={title}
      {...props}
      onClick={(e) => {
        onClick?.(e)
        copy(value)
      }}
    >
      <CopyStateIcon copied={copied} />
      {children}
    </Button>
  )
}
