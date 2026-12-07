import * as React from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useRouterState } from '@tanstack/react-router'
import { useQueryClient } from '@tanstack/react-query'
import {
  LockGlassIcon,
  LockOpenGlassIcon,
  ZapGlassIcon,
} from '@thesvg/ui-react'
import { toast } from '@/components/ui/toast'
import {
  pageActionSpecs,
  pageResource,
  type PageActionSpec,
} from '../lib/palettePageActions'
import { chordFor } from '../components/shell/navModel'
import type { PaletteItem } from '../components/commandPaletteData'
import { appKeys } from '../queries/apps'
import { nodeKeys, useCordonNode, useUncordonNode } from '../queries/nodes'
import { domainKeys, type Domain } from '../queries/domains'
import type { AppDetail } from '../types/appDetail'
import type { NodeResource } from '../types/nodeDetail'
import { usePaletteAppActions } from './usePaletteAppActions'

// Actions for the page being viewed, built from the registry in lib/palettePageActions.ts.
export function usePalettePageActions(): PaletteItem[] {
  const { t } = useTranslation('palette')
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { restartApp, redeployApp } = usePaletteAppActions()
  const cordon = useCordonNode()
  const uncordon = useUncordonNode()
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const page = pageResource(pathname)
  const kind = page?.kind
  const id = page?.id

  return React.useMemo<PaletteItem[]>(() => {
    if (!kind || !id) return []
    const node =
      kind === 'node'
        ? queryClient.getQueryData<NodeResource>(nodeKeys.detail(id))
        : undefined
    const image =
      kind === 'app'
        ? queryClient.getQueryData<AppDetail>(appKeys.detail(id))?.image
        : undefined
    const domainApp =
      kind === 'domain'
        ? queryClient
            .getQueryData<Domain[]>(domainKeys.all)
            ?.find((d) => d.domain === id)?.service_name
        : undefined
    const specs = pageActionSpecs(kind, {
      resource: id,
      schedulable: node?.schedulable,
      domainApp,
    })
    const onDone = (title: string) => toast.add({ title, type: 'success' })
    const onFail = (e: Error) => toast.add({ title: e.message, type: 'error' })

    const run = (spec: PageActionSpec): (() => void) => {
      switch (spec.kind) {
        case 'restart':
          return () => {
            restartApp(id)
          }
        case 'redeploy':
          return () => {
            if (image) redeployApp(id, image)
          }
        case 'cordon':
          return () =>
            cordon.mutate(id, {
              onSuccess: () => onDone(t('pageActions.cordoned', { name: id })),
              onError: onFail,
            })
        case 'uncordon':
          return () =>
            uncordon.mutate(id, {
              onSuccess: () =>
                onDone(t('pageActions.uncordoned', { name: id })),
              onError: onFail,
            })
        case 'navigate':
          return () => {
            if (!spec.to) return
            const name = kind === 'domain' ? 'domain' : 'name'
            const search =
              kind === 'domain'
                ? { app: domainApp ?? '', ...spec.search }
                : spec.search
            void navigate({
              to: spec.to,
              params: { [name]: id },
              search,
              hash: spec.hash,
            })
          }
      }
    }

    return specs
      .filter((s) => s.kind !== 'redeploy' || image)
      .map((spec) => ({
        key: `page-action-${kind}-${spec.id}`,
        label: t(`pageActions.${spec.labelKey}` as 'pageActions.restart', {
          name: id,
        }),
        subtitle: spec.cli.replace('{name}', id),
        group: 'Page actions',
        icon:
          spec.kind === 'cordon' ? (
            <LockGlassIcon size="1.4em" />
          ) : spec.kind === 'uncordon' ? (
            <LockOpenGlassIcon size="1.4em" />
          ) : (
            <ZapGlassIcon size="1.4em" />
          ),
        hint: spec.chordTo ? chordFor(spec.chordTo) : undefined,
        confirm: spec.confirm,
        noHistory: true,
        run: run(spec),
      }))
  }, [
    kind,
    id,
    queryClient,
    t,
    navigate,
    restartApp,
    redeployApp,
    cordon,
    uncordon,
  ])
}

// ref: dda9800b5857
