import { useTranslation } from 'react-i18next'
import { CommandBlock } from '@/components/ui/code-block'
import type { ConnectMode } from './ConnectGuide'
import { activeClient } from '../../lib/cliCommand'
import { Summary } from '@/components/ui/summary'

type Group = 'eks' | 'gke' | 'aks' | 'any' | 'agent'

interface Step {
  key: string
  cmd?: string
}

// Commands are shell text, not UI copy, so they stay out of the locale files.
const STEPS: Record<Group, readonly Step[]> = {
  eks: [
    {
      key: 'endpoint',
      cmd: 'aws eks describe-cluster --name NAME --query cluster.endpoint --output text',
    },
    {
      key: 'ca',
      cmd: 'aws eks describe-cluster --name NAME --query cluster.certificateAuthority.data --output text | base64 --decode',
    },
    { key: 'key', cmd: 'aws iam create-access-key --user-name USER' },
    { key: 'fill' },
  ],
  gke: [
    {
      key: 'endpoint',
      cmd: 'gcloud container clusters describe NAME --location LOCATION --format="value(endpoint)"',
    },
    {
      key: 'ca',
      cmd: 'gcloud container clusters describe NAME --location LOCATION --format="value(masterAuth.clusterCaCertificate)" | base64 --decode',
    },
    {
      key: 'key',
      cmd: 'gcloud iam service-accounts keys create key.json --iam-account SA_EMAIL',
    },
    { key: 'fill' },
  ],
  aks: [
    {
      key: 'endpoint',
      cmd: 'az aks show --resource-group GROUP --name NAME --query fqdn --output tsv',
    },
    {
      key: 'ca',
      cmd: "az aks get-credentials --resource-group GROUP --name NAME --file aks.kubeconfig && grep certificate-authority-data aks.kubeconfig | awk '{print $2}' | base64 --decode",
    },
    {
      key: 'principal',
      cmd: 'az ad sp create-for-rbac --name levelrail-aks --skip-assignment',
    },
    { key: 'fill' },
  ],
  any: [
    {
      key: 'rbac',
      cmd: `${activeClient()} clusters rbac --namespace NAMESPACE`,
    },
    { key: 'kubeconfig', cmd: 'kubectl config view --minify --flatten' },
    {
      key: 'token',
      cmd: 'kubectl create token SERVICE_ACCOUNT --namespace NAMESPACE',
    },
    { key: 'fill' },
  ],
  agent: [{ key: 'options' }, { key: 'manifest' }, { key: 'wait' }],
}

function groupOf(mode: ConnectMode): Group {
  return mode === 'token' || mode === 'kubeconfig' ? 'any' : mode
}

export function ConnectPathGuide({ mode }: Readonly<{ mode: ConnectMode }>) {
  const { t } = useTranslation('clusters')
  const group = groupOf(mode)

  return (
    <details
      open
      className="rounded-(--glinr-radius-card) bg-card p-3 text-sm shadow-(--glinr-elev-1)"
    >
      <Summary className="rounded text-sm font-semibold focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring">
        {t('pathGuide.title')}
      </Summary>
      <ol className="mt-3 flex list-decimal flex-col gap-2 pl-5">
        {STEPS[group].map((s) => (
          <li key={s.key} className="flex flex-col gap-1">
            <span>
              {t(
                `pathGuide.${group}.steps.${s.key}` as 'pathGuide.eks.steps.fill',
              )}
            </span>
            {s.cmd ? <CommandBlock code={s.cmd} wrap /> : null}
          </li>
        ))}
      </ol>
      <dl className="mt-3 flex flex-col gap-2 text-xs">
        <div>
          <dt className="font-medium">{t('pathGuide.permissions')}</dt>
          <dd className="text-muted-foreground">
            {t(`pathGuide.${group}.permissions`)}
          </dd>
        </div>
        <div>
          <dt className="font-medium">{t('pathGuide.next')}</dt>
          <dd className="text-muted-foreground">
            {t(`pathGuide.${group}.result`)}
          </dd>
        </div>
      </dl>
    </details>
  )
}
