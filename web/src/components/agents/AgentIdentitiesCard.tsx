import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { BotGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { EmptyState } from '../ui/empty-state'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { useAbilities } from '@/hooks/useAbilities'
import { useAuthUsername } from '@/hooks/useAuthUsername'
import { agentIdentityListQueryOptions } from '../../queries/agentIdentities'
import { userListQueryOptions } from '../../queries/users'
import type { TokenResource } from '../../types/token'
import { RevokeTokenDialog } from '../RevokeTokenDialog'
import { AgentIdentityRow } from './AgentIdentityRow'
import {
  CreateAgentIdentityDialog,
  type AgentPrefill,
} from './CreateAgentIdentityDialog'

export function AgentIdentitiesCard({
  tokens,
  cli,
  apiURL,
  embedded = false,
}: Readonly<{
  tokens: TokenResource[]
  cli: string
  apiURL: string
  /** Drops the card chrome and header when a settings section supplies them. */
  embedded?: boolean
}>) {
  const { t } = useTranslation('agentIdentities')
  const list = useQuery(agentIdentityListQueryOptions())
  const { data: users } = useQuery(userListQueryOptions())
  const email = useAuthUsername()
  const { can } = useAbilities()
  const [dialog, setDialog] = useState<{ prefill: AgentPrefill | null } | null>(
    null,
  )
  const known = Array.isArray(users) ? users : []
  const viewer = {
    userId: known.find((u) => u.email === email)?.id ?? null,
    isAdmin: can('root'),
  }
  const ownerName = (id: string) => known.find((u) => u.id === id)?.email ?? id
  const agents = list.data?.agents ?? []
  const unenrolled = list.data?.unenrolled_tokens ?? []

  const content = (
    <>
      {unenrolled.length > 0 ? (
        <section
          aria-labelledby="unenrolled-agent-tokens"
          className="space-y-2 rounded-lg border border-border p-3"
        >
          <h3 id="unenrolled-agent-tokens" className="text-sm font-semibold">
            {t('unenrolled.title', { count: unenrolled.length })}
          </h3>
          <p className="text-xs text-muted-foreground">
            {t('unenrolled.description')}
          </p>
          <ul className="space-y-2">
            {unenrolled.map((u) => {
              const token = tokens.find((x) => x.id === u.id)
              return (
                <li key={u.id} className="flex flex-wrap items-center gap-2">
                  <Badge variant="warning">{t('unenrolled.badge')}</Badge>
                  <span className="min-w-0 text-sm break-all">
                    {u.agent_name} ({u.name})
                  </span>
                  <Button
                    size="sm"
                    variant="outline"
                    aria-label={t('unenrolled.enrolFor', {
                      name: u.agent_name,
                    })}
                    onClick={() => {
                      setDialog({ prefill: { name: u.agent_name } })
                    }}
                  >
                    {t('unenrolled.enrol')}
                  </Button>
                  {token ? <RevokeTokenDialog token={token} /> : null}
                </li>
              )
            })}
          </ul>
        </section>
      ) : null}
      {list.isPending ? <ListSkeleton /> : null}
      {list.isError ? (
        <Alert variant="destructive">
          <AlertDescription>{list.error.message}</AlertDescription>
        </Alert>
      ) : null}
      {list.isSuccess && agents.length === 0 ? (
        <EmptyState
          className="gap-2 border-0 bg-transparent py-4"
          icon={<BotGlassIcon size="1.4em" />}
          title={t('card.emptyTitle')}
          description={t('card.emptyDescription')}
          action={
            <Button
              onClick={() => {
                setDialog({ prefill: null })
              }}
            >
              {t('card.create')}
            </Button>
          }
        />
      ) : null}
      {agents.length > 0 ? (
        <ul aria-label={t('card.title')} className="divide-y divide-border">
          {agents.map((a) => (
            <AgentIdentityRow
              key={a.id}
              agent={a}
              ownerName={ownerName(a.owner_user_id)}
              viewer={viewer}
              cli={cli}
              apiURL={apiURL}
            />
          ))}
        </ul>
      ) : null}
    </>
  )
  const dialogEl = (
    <>
      <CreateAgentIdentityDialog
        key={dialog?.prefill?.name ?? 'new'}
        open={dialog !== null}
        prefill={dialog?.prefill ?? null}
        cli={cli}
        apiURL={apiURL}
        onClose={() => {
          setDialog(null)
        }}
      />
    </>
  )
  if (embedded) {
    return (
      <div className="space-y-3 px-4 py-3">
        <div className="flex justify-end">
          <Button
            onClick={() => {
              setDialog({ prefill: null })
            }}
          >
            {t('card.create')}
          </Button>
        </div>
        {content}
        {dialogEl}
      </div>
    )
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('card.title')}</CardTitle>
        <CardDescription>{t('card.description')}</CardDescription>
        <CardAction>
          <Button
            onClick={() => {
              setDialog({ prefill: null })
            }}
          >
            {t('card.create')}
          </Button>
        </CardAction>
      </CardHeader>
      <CardContent className="space-y-3">{content}</CardContent>
      {dialogEl}
    </Card>
  )
}

// ref: 6c0faa681967
