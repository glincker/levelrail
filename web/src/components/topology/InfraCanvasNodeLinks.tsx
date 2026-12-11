import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import type { ProjectTopologyNode } from '../../types/projectTopology'

const LINK_CLASS =
  'rounded-md px-2 py-1.5 max-sm:py-3 text-sm font-medium text-foreground hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring'

// A draft has no page yet, so it gets no links.
export function InfraCanvasNodeLinks({
  node,
  ownerApp,
}: {
  node: ProjectTopologyNode
  ownerApp?: ProjectTopologyNode
}) {
  const { t } = useTranslation('infraCanvas')
  if (node.draft) return null
  return (
    <section aria-label={t('panel.actions')} className="flex flex-col">
      {node.kind === 'app' ? (
        <>
          <Link
            to="/apps/$name/overview"
            params={{ name: node.label }}
            className={LINK_CLASS}
          >
            {t('panel.overview')}
          </Link>
          <Link
            to="/apps/$name/logs"
            params={{ name: node.label }}
            className={LINK_CLASS}
          >
            {t('panel.logs')}
          </Link>
          <Link
            to="/apps/$name/deploys"
            params={{ name: node.label }}
            className={LINK_CLASS}
          >
            {t('panel.deploys')}
          </Link>
          <Link
            to="/apps/$name/domains"
            params={{ name: node.label }}
            className={LINK_CLASS}
          >
            {t('panel.domains')}
          </Link>
        </>
      ) : null}
      {node.kind === 'database' ? (
        <>
          <Link
            to="/databases/$name/overview"
            params={{ name: node.label }}
            className={LINK_CLASS}
          >
            {t('panel.overview')}
          </Link>
          <Link
            to="/databases/$name/logs"
            params={{ name: node.label }}
            className={LINK_CLASS}
          >
            {t('panel.logs')}
          </Link>
          <Link
            to="/databases/$name/metrics"
            params={{ name: node.label }}
            className={LINK_CLASS}
          >
            {t('panel.metrics')}
          </Link>
        </>
      ) : null}
      {ownerApp ? (
        <Link
          to="/apps/$name/domains"
          params={{ name: ownerApp.label }}
          className={LINK_CLASS}
        >
          {t('panel.domains')}
        </Link>
      ) : null}
    </section>
  )
}

// ref: 2b8e66ebec84
