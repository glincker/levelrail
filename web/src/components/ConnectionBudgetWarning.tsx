import { Alert, AlertDescription } from '@/components/ui/alert'
import { useDebouncedValue } from '../hooks/useDebouncedValue'
import { useConnectionBudget } from '../queries/connectionBudget'

const MAX_REPLICAS = 10000

// Advice only: it never disables the control it sits under.
export function ConnectionBudgetWarning({
  appName,
  current,
  replicas,
  overOnly = false,
}: {
  appName: string
  current: number
  replicas: number
  overOnly?: boolean
}) {
  const target = useDebouncedValue(replicas, 400)
  const scalingUp =
    Number.isInteger(target) && target > current && target <= MAX_REPLICAS
  const { data } = useConnectionBudget(appName, target, scalingUp)
  if (!scalingUp || replicas !== target) return null
  return (data?.databases ?? []).map((d) =>
    d.status === 'over' ? (
      <Alert key={d.database} variant="warning" role="status">
        <AlertDescription>{d.message}</AlertDescription>
      </Alert>
    ) : d.status === 'unknown' && !overOnly ? (
      <p key={d.database} className="text-xs text-muted-foreground">
        {d.message}
      </p>
    ) : null,
  )
}

// ref: 8ca2b3f5976b
