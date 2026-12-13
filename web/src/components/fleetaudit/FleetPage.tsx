import { useTranslation } from 'react-i18next'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { PageTemplate } from '../shell/PageTemplate'
import { FleetAuditTab } from './FleetAuditTab'
import { StartOrderTab } from './StartOrderTab'

export function FleetPage() {
  const { t } = useTranslation('fleetAudit')
  return (
    <PageTemplate title={t('title')} description={t('subtitle')} width="wide">
      <Tabs defaultValue="audit">
        <TabsList>
          <TabsTrigger value="audit">{t('tabs.audit')}</TabsTrigger>
          <TabsTrigger value="order">{t('tabs.order')}</TabsTrigger>
        </TabsList>
        <TabsContent value="audit">
          <FleetAuditTab />
        </TabsContent>
        <TabsContent value="order">
          <StartOrderTab />
        </TabsContent>
      </Tabs>
    </PageTemplate>
  )
}

// ref: 33e87720c118
