import { useTranslation } from 'react-i18next'
import { useEffect, useState } from 'react'
import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useSuspenseQuery } from '@tanstack/react-query'
import { toast } from '@/components/ui/toast'
import { GitProviderPage } from '@/components/settings/GitProviderPage'
import { GitHubAppConnectionCard } from '../../components/GitHubAppConnectionCard'
import { GitBotIdentityCard } from '@/components/settings/GitBotIdentityCard'
import { GitHubAppConfirmInstallation } from '../../components/GitHubAppConfirmInstallation'
import { githubAppStatusQueryOptions } from '../../queries/githubApp'
import { ingressSettingsQueryOptions } from '../../queries/domains'
import {
  SettingsCardSkeleton,
  SettingsHeaderSkeleton,
} from '@/components/settings/SettingsSkeletons'

// Account-level, not scoped to one app: lives under routes/settings/
// next to backup-targets.tsx and tokens.tsx, the same reasoning those
// files' own header comments give for their placement. Typed loader
// primes both queries this page needs (connection status, ingress
// settings for the primary-domain check) before render, the same
// pattern backup-targets.tsx already established.
//
// This page covers only what internal/api's GitHub App routes actually
// do: connecting/viewing status/disconnecting, and (once connected) a
// repo/branch picker feeding CreateAppFromGitFields.tsx. It does not
// cover auto-deploy-on-push or PR preview environments: neither exists
// on the backend yet, both are explicit, separate follow-up work.
export const Route = createFileRoute('/settings/github-app')({
  loader: ({ context: { queryClient } }) =>
    Promise.all([
      queryClient.ensureQueryData(githubAppStatusQueryOptions()),
      queryClient.ensureQueryData(ingressSettingsQueryOptions()),
    ]),
  component: GitHubAppSettingsPage,
  pendingComponent: GitHubAppSettingsSkeleton,
})

function GitHubAppSettingsSkeleton() {
  return (
    <div className="space-y-6" aria-hidden="true">
      <SettingsHeaderSkeleton icon />
      <SettingsCardSkeleton rows={1} rowVariant="status" />
    </div>
  )
}

function GitHubAppSettingsPage() {
  const { t } = useTranslation('panelCopy')
  // Primed by the loader; read here too so this route re-renders if a
  // mutation elsewhere invalidates the same query key, same convention
  // BackupTargetsPage already follows.
  useSuspenseQuery(githubAppStatusQueryOptions())
  const navigate = useNavigate()

  // An installation GitHub redirected back with that needs an explicit yes.
  const [pendingID, setPendingID] = useState(() => {
    const params = new URLSearchParams(window.location.search)
    const id = Number(params.get('installation_id'))
    return params.get('github_app') === 'confirm' && id > 0 ? id : 0
  })

  // GitHub's post-install redirect (setup_url,
  // internal/api's handleGitHubAppInstalled) lands back here with
  // ?github_app=installed on success: a one-time toast, then the query
  // param is stripped so a page refresh doesn't re-show it.
  useEffect(() => {
    const params = new URLSearchParams(window.location.search)
    if (params.get('github_app') === 'installed') {
      toast.add({
        title: t('githubApp.installedTitle'),
        description: t('githubApp.installedDescription'),
        type: 'success',
      })
      void navigate({ to: '/settings/github-app', replace: true })
    }
    // Only reacting to the initial redirect landing, not to navigate's
    // own identity churn on every render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  return (
    <GitProviderPage provider="github">
      {pendingID ? (
        <GitHubAppConfirmInstallation
          installationID={pendingID}
          onDone={() => {
            setPendingID(0)
            void navigate({ to: '/settings/github-app', replace: true })
          }}
        />
      ) : null}
      <GitHubAppConnectionCard />
      <GitBotIdentityCard />
    </GitProviderPage>
  )
}
