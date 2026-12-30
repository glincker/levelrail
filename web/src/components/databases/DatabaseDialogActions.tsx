import { useNavigate } from '@tanstack/react-router'
import type { DatabaseDialog } from '../../lib/paletteAction'
import { ConnectAppDialog } from './overview/ConnectAppDialog'

/** Opens a page dialog for a ?dialog= link from the command palette. */
export function DatabaseDialogActions({
  database,
  engine,
  dialog,
}: Readonly<{
  database: string
  engine?: string
  dialog: DatabaseDialog | undefined
}>) {
  const navigate = useNavigate()
  if (dialog !== 'connect-app') return null
  return (
    <ConnectAppDialog
      database={database}
      engine={engine}
      onOpenChange={(open) => {
        if (open) return
        void navigate({
          to: '.',
          search: (prev: Record<string, unknown>) => ({
            ...prev,
            dialog: undefined,
          }),
          replace: true,
        })
      }}
    />
  )
}

// ref: bff97c200099
