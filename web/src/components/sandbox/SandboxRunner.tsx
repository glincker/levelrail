import { useState } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Button } from '@/components/ui/button'
import { CARD_SURFACE } from '@/components/ui/card'
import { NativeSelect } from '@/components/ui/native-select'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { cn } from '@/lib/utils'
import { useInstaboxAccounts } from '../../queries/instabox'
import { ConnectForm } from './ConnectForm'
import { SandboxWorkspace } from './SandboxWorkspace'

/** Runs commands in a box, or asks to connect an account first. */
export function SandboxRunner({
  account,
  defaultCommand = '',
}: {
  /** Leave out to let the person pick when there are several accounts. */
  account?: string
  defaultCommand?: string
}) {
  const t = useUntypedNamespaceT('instabox')
  const accounts = useInstaboxAccounts()
  const [chosen, setChosen] = useState('')

  if (accounts.isPending) {
    return (
      <div role="status" aria-label={t('loading')}>
        <TableSkeleton columnCount={3} rowCount={2} />
      </div>
    )
  }
  if (!accounts.data) {
    return (
      <div role="alert" className={cn(CARD_SURFACE, 'space-y-3 p-5 text-sm')}>
        <p className="break-words text-destructive">
          {`${t('loadError')}. ${accounts.error.message}`}
        </p>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => void accounts.refetch()}
        >
          {t('retry')}
        </Button>
      </div>
    )
  }
  const id =
    account ??
    (accounts.data.find((a) => a.id === chosen) ?? accounts.data.at(0))?.id
  if (!id) return <ConnectForm />
  return (
    <div className="space-y-3">
      {account === undefined && accounts.data.length > 1 ? (
        <NativeSelect
          aria-label={t('account.select')}
          value={id}
          onChange={(e) => {
            setChosen(e.target.value)
          }}
        >
          {accounts.data.map((a) => (
            <option key={a.id} value={a.id}>
              {a.name}
            </option>
          ))}
        </NativeSelect>
      ) : null}
      {/* Keyed, so a box of one account is never used with another. */}
      <SandboxWorkspace key={id} account={id} defaultCommand={defaultCommand} />
    </div>
  )
}

// ref: dc5be26e5020
