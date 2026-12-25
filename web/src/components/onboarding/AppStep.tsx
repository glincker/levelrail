import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { NewAppWizard } from '../newapp/NewAppWizard'
import { useOnboardingFlow } from './onboardingContext'
import { ReadyAppPicker } from './ReadyAppPicker'

/** AppStep deploys without leaving setup: a repository through the usual analysis, or a ready made app. */
export default function AppStep() {
  const { t } = useTranslation('onboarding')
  const { intent, update, setDraft, goTo } = useOnboardingFlow()
  const ready = intent === 'ready'
  const created = (name: string) => {
    update({ app: { name, at: Date.now() } })
    goTo('live')
  }
  return (
    <div className="space-y-4">
      {ready ? (
        <ReadyAppPicker onDeployed={created} />
      ) : (
        <NewAppWizard onCreated={created} />
      )}
      <Button
        type="button"
        variant="link"
        className="px-0 text-muted-foreground"
        onClick={() => {
          setDraft({ source: undefined, template: undefined, app: undefined })
          update({ intent: ready ? 'code' : 'ready' })
        }}
      >
        {ready ? t('app.useCode') : t('app.useReady')}
      </Button>
    </div>
  )
}

// ref: 8aa18d9c08f3
