import { Fragment } from 'react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import './accessStrip.css'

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
    <ol aria-label={t('strip.pathLabel')} className="ars-path">
      {nodes.map((n, i) => (
        <Fragment key={n.id}>
          {i > 0 ? (
            <li
              aria-hidden="true"
              className={cn('ars-seg', n.active && 'ars-seg-live')}
            />
          ) : null}
          <li className={cn('ars-node', n.active && 'ars-node-live')}>
            <span aria-hidden="true" className="ars-dot" />
            {t(`strip.path.${n.id}`)}
          </li>
        </Fragment>
      ))}
    </ol>
  )
}

// ref: e7d082bd1833
