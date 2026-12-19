import { Link, useNavigate } from '@tanstack/react-router'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { formatNode } from '../../lib/viewContext'
import { useAppListOptional } from '../../queries/apps'
import { useNodeListOptional } from '../../queries/nodes'
import { NodeCapacityCard } from '../nodes/NodeCapacityCard'
import { NODE_PARAM, SHEET_PARAM, type SheetTab } from './resourceSheetTabs'

function AppsOnServer({ nodeId }: { nodeId: string }) {
  const t = useUntypedNamespaceT('canvas')
  const navigate = useNavigate()
  const { data } = useAppListOptional()
  const apps = (data ?? []).filter((a) => a.node_id === nodeId)
  if (apps.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">
        {t('sheet.server.noApps')}
      </p>
    )
  }
  return (
    <ul className="space-y-1">
      {apps.map((a) => (
        <li key={a.name}>
          <button
            type="button"
            className="w-full rounded-md px-2 py-1.5 text-left text-sm font-medium outline-hidden hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring"
            onClick={() =>
              void navigate({
                to: '.',
                search: (prev: Record<string, unknown>) => ({
                  ...prev,
                  [NODE_PARAM]: formatNode({ kind: 'app', name: a.name }),
                  [SHEET_PARAM]: 'overview',
                }),
              })
            }
          >
            {a.name}
          </button>
        </li>
      ))}
    </ul>
  )
}

// The sheet is keyed by server name, so the id for the capacity and node routes comes from the node list.
export function ServerSheetBody({
  name,
  tab,
}: {
  name: string
  tab: SheetTab
}) {
  const t = useUntypedNamespaceT('canvas')
  const { data: nodes } = useNodeListOptional()
  const nodeId = nodes?.find((n) => n.name === name)?.id
  if (!nodeId) return null
  if (tab === 'apps') {
    return (
      <div className="p-3">
        <AppsOnServer nodeId={nodeId} />
      </div>
    )
  }
  if (tab === 'settings') {
    return (
      <div className="flex flex-col items-start gap-2 p-4">
        <p className="text-sm text-muted-foreground">
          {t('sheet.server.settingsHint')}
        </p>
        <Link
          to="/nodes/$id"
          params={{ id: nodeId }}
          className="rounded-md text-sm font-medium text-primary underline-offset-4 outline-hidden hover:underline focus-visible:ring-2 focus-visible:ring-ring"
        >
          {t('sheet.server.openSettings')}
        </Link>
      </div>
    )
  }
  return <NodeCapacityCard nodeId={nodeId} />
}
