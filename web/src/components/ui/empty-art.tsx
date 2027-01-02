import { cn } from '@/lib/utils'

/** Decorative art for a true zero state: hidden on phones, sized to avoid layout shift. */
export function EmptyArt({
  src,
  className,
}: Readonly<{ src: string; className?: string }>) {
  return (
    <img
      src={src}
      alt=""
      width={160}
      height={160}
      loading="lazy"
      className={cn(
        'hidden size-40 shrink-0 object-contain sm:block',
        className,
      )}
    />
  )
}

// ref: 3768804987e1
