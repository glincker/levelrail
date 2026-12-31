import { useTranslation } from 'react-i18next'
import {
  Card,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'

export function UserAccountRequiredCard() {
  const { t } = useTranslation('settings')
  return (
    <Card id="sign-in-security" className="scroll-mt-24">
      <CardHeader>
        <CardTitle>{t('accountPage.userAccountRequired.title')}</CardTitle>
        <CardDescription>
          {t('accountPage.userAccountRequired.body')}
        </CardDescription>
      </CardHeader>
    </Card>
  )
}
