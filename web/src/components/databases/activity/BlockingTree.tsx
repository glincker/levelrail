import { useTranslation } from 'react-i18next'
import type {
  DatabaseSession,
  SessionNode,
} from '../../../queries/databaseSessions'
import { SessionRow } from './SessionRow'

export function BlockingTree({
  databaseName,
  nodes,
  sessions,
  mayAct,
}: {
  databaseName: string
  nodes: SessionNode[]
  sessions: Map<number, DatabaseSession>
  mayAct: boolean
}) {
  const { t } = useTranslation('dbActivity')
  return (
    <ul className="space-y-2">
      {nodes.map((node) => {
        const session = sessions.get(node.pid)
        return (
          <li key={node.pid} className="space-y-2">
            {session ? (
              <SessionRow
                databaseName={databaseName}
                session={session}
                mayAct={mayAct}
              />
            ) : (
              <p className="text-xs text-muted-foreground">
                {t('unknownBlocker')}
              </p>
            )}
            {node.blocks?.length ? (
              <div className="border-l-2 border-border pl-3">
                <BlockingTree
                  databaseName={databaseName}
                  nodes={node.blocks}
                  sessions={sessions}
                  mayAct={mayAct}
                />
              </div>
            ) : null}
          </li>
        )
      })}
    </ul>
  )
}

// ref: c207f30a40f0
