import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { PageTemplate } from '../components/shell/PageTemplate'
import { AgentSignInApproval } from '../components/agents/AgentSignInApproval'

interface AgentSignInSearch {
  code?: string
}

// A plain function, not zod: validateSearch runs during eager route matching.
function validateAgentSignInSearch(
  search: Record<string, unknown>,
): AgentSignInSearch {
  const { code } = search
  return typeof code === 'string' ? { code } : {}
}

export const Route = createFileRoute('/agent-sign-in')({
  validateSearch: validateAgentSignInSearch,
  component: AgentSignInPage,
})

function AgentSignInPage() {
  const { t } = useTranslation('agentIdentities')
  const { code } = Route.useSearch()
  return (
    <PageTemplate
      title={t('signIn.pageTitle')}
      description={t('signIn.pageDescription')}
    >
      <AgentSignInApproval initialCode={code ?? ''} />
    </PageTemplate>
  )
}

// ref: 777dc52d77c6
