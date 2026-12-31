import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '../../hooks/useAbilities'
import { AllowDialog } from './AllowDialog'

/** The way out of a deploy refused for a license, shown next to the refusal. */
export function LicenseBlockFix({ appName }: Readonly<{ appName: string }>) {
  const { t } = useTranslation('deployPolicies')
  const { can } = useAbilities()
  const [allowing, setAllowing] = useState(false)
  return (
    <div className="flex flex-wrap items-center gap-2">
      <p className="text-xs text-muted-foreground">
        {t(can('root') ? 'licenseFix.hint' : 'licenseFix.askAdmin')}
      </p>
      {can('root') ? (
        <Button
          type="button"
          size="sm"
          onClick={() => {
            setAllowing(true)
          }}
        >
          {t('licenseFix.allow')}
        </Button>
      ) : null}
      {allowing ? (
        <AllowDialog
          app={appName}
          rule="refused_licenses"
          onClose={() => {
            setAllowing(false)
          }}
        />
      ) : null}
    </div>
  )
}
