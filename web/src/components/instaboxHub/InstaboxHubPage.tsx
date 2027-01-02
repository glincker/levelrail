import { Fragment, useState } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { BrandTile } from '@/components/BrandLogoBadge'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { NativeSelect } from '@/components/ui/native-select'
import { useCanDeploy } from '../../hooks/useCanDeploy'
import {
  useDisconnectInstabox,
  useInstaboxAccounts,
  useInstaboxPlan,
  type InstaboxAccount,
} from '../../queries/instabox'
import { IsolationHero } from './IsolationHero'
import { PlanBar } from './PlanBar'
import { PlanBadge, SandboxBadge } from '../sandbox/SandboxBadge'
import { SandboxRunner } from '../sandbox/SandboxRunner'
import { UseCases } from './UseCases'

function AccountControls({
  accounts,
  account,
  onSelect,
}: {
  accounts: InstaboxAccount[]
  account: InstaboxAccount
  onSelect: (id: string) => void
}) {
  const t = useUntypedNamespaceT('instabox')
  const canWrite = useCanDeploy()
  const disconnect = useDisconnectInstabox()
  const { data: plan } = useInstaboxPlan(account.id)
  const [asking, setAsking] = useState(false)
  const close = () => {
    setAsking(false)
    disconnect.reset()
  }
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2 text-sm">
      {accounts.length > 1 ? (
        <NativeSelect
          aria-label={t('account.select')}
          value={account.id}
          onChange={(e) => {
            onSelect(e.target.value)
          }}
        >
          {accounts.map((a) => (
            <option key={a.id} value={a.id}>
              {a.name}
            </option>
          ))}
        </NativeSelect>
      ) : null}
      <span className="min-w-0 break-words text-muted-foreground">
        {t('account.connected', { name: account.name, login: account.login })}
      </span>
      {plan?.tier ? (
        <PlanBadge
          tier={plan.tier}
          label={t('plan.tier', {
            tier: plan.tier.charAt(0).toUpperCase() + plan.tier.slice(1),
          })}
        />
      ) : null}
      <Button
        size="sm"
        variant="outline"
        disabled={!canWrite}
        onClick={() => {
          setAsking(true)
        }}
      >
        {t('account.disconnect')}
      </Button>
      <ConfirmDialog
        open={asking}
        onOpenChange={(open) => {
          if (!open) close()
        }}
        tone="destructive"
        title={t('account.disconnectTitle')}
        consequences={[
          t('account.disconnectWhich', {
            name: account.name,
            login: account.login,
          }),
          t('account.disconnectBoxes'),
        ]}
        confirmLabel={t('account.disconnect')}
        pending={disconnect.isPending}
        error={disconnect.error?.message}
        onConfirm={() => {
          disconnect.mutate(account.id, { onSuccess: close })
        }}
      />
    </div>
  )
}

const BRAND = 'InstaBox'

export function InstaboxHubPage() {
  const t = useUntypedNamespaceT('instabox')
  const accounts = useInstaboxAccounts()
  const [chosen, setChosen] = useState('')
  const account =
    accounts.data?.find((a) => a.id === chosen) ?? accounts.data?.[0]
  return (
    <PageTemplate
      title={t('title')}
      logo={<BrandTile name="instabox" label={BRAND} size="lg" labelled />}
      status={<SandboxBadge kind="beta" label={t('beta')} />}
      actions={
        accounts.data && account ? (
          <AccountControls
            key={account.id}
            accounts={accounts.data}
            account={account}
            onSelect={setChosen}
          />
        ) : undefined
      }
      width="wide"
    >
      <div className="space-y-6">
        {account ? (
          <Fragment key={account.id}>
            <PlanBar account={account.id} />
            <SandboxRunner account={account.id} />
          </Fragment>
        ) : (
          <>
            {accounts.data ? <IsolationHero /> : null}
            <SandboxRunner />
            {accounts.data ? <UseCases /> : null}
          </>
        )}
      </div>
    </PageTemplate>
  )
}

// ref: 71d3cdea972a
