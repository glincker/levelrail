import { Fragment } from 'react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'

// Hairline of how traffic arrives; lit nodes are the part a live route reaches.
export function AccessPathLine({
  live,
  edgeLive,
}: {
  live: boolean
  edgeLive: boolean
}) {
  const { t } = useTranslation('accessSetup')
  const nodes = [
    { id: 'internet', active: live },
    { id: 'edge', active: edgeLive },
    { id: 'server', active: live },
    { id: 'app', active: live },
  ] as const
  return (
    <ol
      aria-label={t('strip.pathLabel')}
      className="flex items-center gap-1.5 text-xs"
    >
      {nodes.map((n, i) => (
        <Fragment key={n.id}>
          {i > 0 ? (
            <li
              aria-hidden="true"
              className={cn(
                'h-px min-w-2 flex-1',
                n.active ? 'bg-state-accent' : 'bg-foreground/15',
              )}
            />
          ) : null}
          <li
            className={cn(
              'flex items-center gap-1',
              n.active ? 'text-foreground' : 'text-muted-foreground',
            )}
          >
            <span
              aria-hidden="true"
              className={cn(
                'size-2 rounded-full',
                n.active
                  ? 'bg-state-accent'
                  : 'ring-1 ring-muted-foreground ring-inset',
              )}
            />
            {t(`strip.path.${n.id}`)}
          </li>
        </Fragment>
      ))}
    </ol>
  )
}

// ref: e7d082bd1833
