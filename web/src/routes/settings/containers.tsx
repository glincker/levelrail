import { useMemo, useState } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import {
  BoxGlassIcon,
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CircleMinusGlassIcon,
  LayersGlassIcon,
} from '@thesvg/ui-react'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { Badge } from '@/components/ui/badge'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { EmptyState } from '@/components/ui/empty-state'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { ApiError } from '../../lib/apiError'
import { useContainers } from '../../queries/containers'
import type { ContainerPort, ContainerResource } from '../../queries/containers'
import { ContainerRowActions } from '../../components/ContainerRowActions'
import { ExternalAppBadge } from '../../components/externalApps/ExternalAppBadge'
import { useTranslation } from 'react-i18next'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { OrphanReaperCard } from '../../components/OrphanReaperCard'
import { Tabs, TabsList, TabsTrigger, TabsContent } from '@/components/ui/tabs'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { EventsPanel } from '../../components/containerManager/EventsPanel'
import { VolumesPanel } from '../../components/containerManager/VolumesPanel'
import { ImagesPanel } from '../../components/containerManager/ImagesPanel'
import { ContainerTerminalSheet } from '../../components/containerManager/ContainerTerminalSheet'
import { ContainerFilesSheet } from '../../components/containerManager/ContainerFilesSheet'
import { ManagedContainerActions } from '../../components/containerManager/ManagedContainerActions'
import { appFromContainer } from '../../components/containerManager/appFromContainer'
import { useAppListOptional } from '../../queries/apps'
import { ClipReveal } from '@/components/ui/ClipReveal'

// Web equivalent of "levelrail-cli containers": GET
// /api/v1/system/containers, every container Docker knows about on this
// node whether or not it's managed by this platform. A Managed container
// stays read-only here (see internal/api/containers.go's own doc
// comment): stop/start/restart it from its own app page instead, which
// updates desired state correctly. An Orphaned one has no desired state
// to fight, so ContainerRowActions offers stop/remove/claim for it.
export const Route = createFileRoute('/settings/containers')({
  component: ContainersPage,
})

function formatPorts(ports: ContainerPort[]): string {
  if (ports.length === 0) return '-'
  return ports
    .map((p) => `${p.host_port}->${p.container_port}/${p.protocol}`)
    .join(', ')
}

const COLUMNS: ResponsiveColumn<ContainerResource>[] = [
  {
    id: 'name',
    header: 'Name',
    primary: true,
    cell: (c) => (
      <span className="block truncate font-medium text-foreground">
        <ClipReveal text={c.name} />
        {c.name}
      </span>
    ),
  },
  {
    id: 'status',
    header: 'Status',
    width: 'w-28',
    cell: (c) => (
      <Badge variant={c.running ? 'success' : 'muted'}>
        {c.running ? (
          <CircleCheckGlassIcon className="text-tone-success" size="1.4em" />
        ) : (
          <CircleMinusGlassIcon size="1.4em" />
        )}
        {c.running ? 'Running' : 'Stopped'}
      </Badge>
    ),
  },
  {
    id: 'ownership',
    header: 'Ownership',
    width: 'w-28',
    priority: 2,
    cell: (c) =>
      c.external_app ? (
        <ExternalAppBadge name={c.external_app} />
      ) : (
        <Badge variant={c.managed ? 'outline' : 'warning'}>
          {c.managed ? 'Managed' : 'Orphaned'}
        </Badge>
      ),
  },
  {
    id: 'image',
    header: 'Image',
    priority: 2,
    cell: (c) => (
      <span className="block truncate font-mono text-muted-foreground">
        <ClipReveal text={c.image} />
        {c.image}
      </span>
    ),
  },
  {
    id: 'ports',
    header: 'Ports',
    priority: 3,
    cell: (c) => (
      <span className="block truncate font-mono text-muted-foreground">
        <ClipReveal text={formatPorts(c.ports)} />
        {formatPorts(c.ports)}
      </span>
    ),
  },
]

function ContainersPage() {
  const { t } = useTranslation('settings')
  const tm = useUntypedNamespaceT('containerManager')
  const { data: containers, isLoading, isError, error } = useContainers()
  const apps = useAppListOptional().data
  const appNames = useMemo(
    () => new Set((apps ?? []).map((a) => a.name)),
    [apps],
  )
  const [terminalApp, setTerminalApp] = useState<string | null>(null)
  const [filesApp, setFilesApp] = useState<string | null>(null)

  return (
    <PageTemplate
      icon={<LayersGlassIcon size="1.4em" />}
      title={t('containersPage.title')}
      description={t('containersPage.description')}
    >
      <Tabs defaultValue="containers">
        <TabsList>
          <TabsTrigger value="containers">{tm('tabs.containers')}</TabsTrigger>
          <TabsTrigger value="images">{tm('tabs.images')}</TabsTrigger>
          <TabsTrigger value="volumes">{tm('tabs.volumes')}</TabsTrigger>
          <TabsTrigger value="events">{tm('tabs.events')}</TabsTrigger>
        </TabsList>
        <TabsContent value="containers" className="space-y-4">
          <OrphanReaperCard />

          {isLoading ? <ListSkeleton rows={5} /> : null}

          {isError ? (
            error instanceof ApiError && error.status === 501 ? (
              <Alert>
                <CircleAlertGlassIcon
                  className="text-tone-danger"
                  size="1.4em"
                />
                <AlertTitle>{t('containersPage.notAvailable')}</AlertTitle>
                <AlertDescription>{error.message}</AlertDescription>
              </Alert>
            ) : (
              <Alert variant="destructive">
                <CircleAlertGlassIcon
                  className="text-tone-danger"
                  size="1.4em"
                />
                <AlertTitle>{t('containersPage.listFailed')}</AlertTitle>
                <AlertDescription>{error.message}</AlertDescription>
              </Alert>
            )
          ) : null}

          {!isLoading && !isError && containers ? (
            containers.length === 0 ? (
              <EmptyState
                className="gap-2 border-0 bg-transparent py-4"
                icon={<BoxGlassIcon className="size-6" />}
                title={t('containersPage.emptyTitle')}
                description={t('containersPage.emptyDescription')}
              />
            ) : (
              <ResponsiveTable
                rows={containers}
                columns={COLUMNS}
                getRowId={(c) => c.name}
                ariaLabel={t('containersPage.title')}
                renderActions={(c) => {
                  if (c.external_app) return null
                  if (!c.managed) return <ContainerRowActions name={c.name} />
                  const app = appFromContainer(c.name, appNames)
                  return app ? (
                    <ManagedContainerActions
                      app={app}
                      running={c.running}
                      onTerminal={setTerminalApp}
                      onFiles={setFilesApp}
                    />
                  ) : null
                }}
              />
            )
          ) : null}
        </TabsContent>
        <TabsContent value="images">
          <ImagesPanel />
        </TabsContent>
        <TabsContent value="volumes">
          <VolumesPanel />
        </TabsContent>
        <TabsContent value="events">
          <EventsPanel />
        </TabsContent>
      </Tabs>
      <ContainerTerminalSheet
        app={terminalApp}
        onClose={() => setTerminalApp(null)}
      />
      <ContainerFilesSheet app={filesApp} onClose={() => setFilesApp(null)} />
    </PageTemplate>
  )
}
