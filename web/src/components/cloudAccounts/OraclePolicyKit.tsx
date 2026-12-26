import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { CodeBlock } from '@/components/ui/code-block'
import { Input } from '@/components/ui/input'
import { messageOf } from '../../lib/cloudAwsServices'
import { useOraclePolicyKit } from '../../queries/oraclePolicyKit'

export function OraclePolicyKit() {
  const { t } = useTranslation('cloudAccounts')
  const kit = useOraclePolicyKit()
  const [group, setGroup] = useState('')
  const [compartment, setCompartment] = useState('')
  const [manage, setManage] = useState(false)
  return (
    <details className="space-y-2 rounded-lg border border-border p-3">
      <summary className="cursor-pointer text-sm font-medium">
        {t('oraclePolicy.title')}
      </summary>
      <p className="text-xs text-muted-foreground">{t('oraclePolicy.note')}</p>
      <Input
        value={group}
        aria-label={t('oraclePolicy.group')}
        placeholder={t('oraclePolicy.group')}
        onChange={(e) => {
          setGroup(e.target.value)
        }}
      />
      <Input
        value={compartment}
        aria-label={t('oraclePolicy.compartment')}
        placeholder={t('oraclePolicy.compartment')}
        onChange={(e) => {
          setCompartment(e.target.value)
        }}
      />
      <label className="flex items-center gap-2 text-sm">
        <Checkbox
          checked={manage}
          onCheckedChange={(v) => {
            setManage(v === true)
          }}
        />
        {t('oraclePolicy.manage')}
      </label>
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={
          group.trim() === '' || compartment.trim() === '' || kit.isPending
        }
        onClick={() => {
          kit.mutate({
            group_name: group.trim(),
            compartment: compartment.trim(),
            manage,
          })
        }}
      >
        {t('oraclePolicy.show')}
      </Button>
      {kit.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {messageOf(kit.error)}
        </p>
      ) : null}
      {kit.data ? (
        <div className="space-y-2">
          <CodeBlock
            code={kit.data.policy_text}
            title={kit.data.policy_name}
            label={t('oraclePolicy.policy')}
            wrap
          />
          <CodeBlock
            code={kit.data.oci_cli}
            title={t('oraclePolicy.cli')}
            label={t('oraclePolicy.cli')}
            wrap
          />
          <ul className="list-disc pl-4 text-xs text-muted-foreground">
            {(kit.data.notes ?? []).map((n) => (
              <li key={n}>{n}</li>
            ))}
          </ul>
        </div>
      ) : null}
    </details>
  )
}

// ref: a81353d0c2c8
