import * as React from 'react'
import { useNavigate, useRouterState } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ZapGlassIcon } from '@thesvg/ui-react'
import { toast } from '@/components/ui/toast'
import { copyText } from '@/lib/clipboard'
import { appPagePath } from '@/lib/appPins'
import { usePinnedPages } from '@/hooks/usePinnedPages'
import { useAbilities } from '@/hooks/useAbilities'
import { pageResource } from '../../lib/palettePageActions'
import { appDetailQueryOptions } from '../../queries/apps'
import { appNetworkQueryOptions } from '../../queries/appNetwork'
import { databaseDetailQueryOptions } from '../../queries/databases'
import { ingressSettingsQueryOptions } from '../../queries/domains'
import { restoreHistoryListQueryOptions } from '../../queries/restoreHistory'
import { useVerifyRestore } from '../../queries/restoreVerification'
import { appUrlFrom } from '../overview/useAppUrl'
import type { PaletteItem } from '../commandPaletteData'

export interface ItemContextInput {
  app?: {
    name: string
    pinned: boolean
    url: string | null
    /** Canvas app nodes already have their own copy action. */
    offerCopy: boolean
  }
  database?: {
    name: string
    canConnect: boolean
    canVerify: boolean
  }
  labels: {
    pin: string
    unpin: string
    open: string
    copy: string
    connect: string
    verify: string
    verifyKeywords: string
  }
  togglePin: (name: string) => void
  openUrl: (url: string) => void
  copyUrl: (url: string) => void
  connect: (database: string) => void
  verify: () => void
}

export function buildItemContextItems(input: ItemContextInput): PaletteItem[] {
  const { app, database, labels } = input
  const item = (
    id: string,
    label: string,
    subtitle: string,
    run: () => void,
    keywords?: string,
  ): PaletteItem => ({
    key: `item-action-${id}`,
    label,
    subtitle,
    keywords,
    group: 'Page actions',
    icon: <ZapGlassIcon size="1.4em" />,
    noHistory: true,
    run,
  })
  const out: PaletteItem[] = []
  if (app) {
    out.push(
      item('pin', app.pinned ? labels.unpin : labels.pin, app.name, () => {
        input.togglePin(app.name)
      }),
    )
    const url = app.url
    if (url) {
      out.push(
        item('open', labels.open, url, () => {
          input.openUrl(url)
        }),
      )
      if (app.offerCopy) {
        out.push(
          item('copy-url', labels.copy, url, () => {
            input.copyUrl(url)
          }),
        )
      }
    }
  }
  if (database?.canConnect) {
    out.push(
      item('connect-app', labels.connect, database.name, () => {
        input.connect(database.name)
      }),
    )
  }
  if (database?.canVerify) {
    out.push(
      item(
        'verify-restore',
        labels.verify,
        database.name,
        input.verify,
        labels.verifyKeywords,
      ),
    )
  }
  return out
}

/** One-click actions for the app or database in view (page, or Canvas app node). */
export function useItemContextPaletteItems(): PaletteItem[] {
  const navigate = useNavigate()
  const { t: tApp } = useTranslation('appPins', { useSuspense: false })
  const { t: tDb } = useTranslation('dbOverview', { useSuspense: false })
  const { t: tVerify } = useTranslation('restoreReverify', {
    useSuspense: false,
  })
  const { t: tRestore } = useTranslation('restoreVerification', {
    useSuspense: false,
  })
  const { t: tPalette } = useTranslation('palette', { useSuspense: false })
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const search = useRouterState({ select: (s) => s.location.search })
  const page = pageResource(pathname)
  const node = (search as Record<string, unknown>).node
  const nodeApp =
    !page && typeof node === 'string' && node.startsWith('app:')
      ? node.slice('app:'.length)
      : ''
  const appName = page?.kind === 'app' ? page.id : nodeApp
  const dbName = page?.kind === 'database' ? page.id : ''
  const canWrite = useAbilities().can('write')
  const { isPinned, toggle } = usePinnedPages()

  // Cache only: the app pages already load these, the palette must not.
  const detail = useQuery({
    ...appDetailQueryOptions(appName),
    enabled: false,
  }).data
  const network = useQuery({
    ...appNetworkQueryOptions(appName),
    enabled: false,
  }).data
  const ingress = useQuery({
    ...ingressSettingsQueryOptions(),
    enabled: false,
  }).data
  const database = useQuery({
    ...databaseDetailQueryOptions(dbName),
    enabled: false,
  }).data
  const restores = useQuery({
    ...restoreHistoryListQueryOptions(dbName),
    enabled: Boolean(dbName) && canWrite,
  }).data
  const restoreId =
    restores?.find((r) => r.status === 'succeeded')?.id ?? undefined
  const { mutate: verifyRestore } = useVerifyRestore(dbName, restoreId ?? '')

  const appPinned = isPinned(appPagePath(appName))
  const url =
    appName && detail ? appUrlFrom(detail, network, undefined, ingress) : null
  const offerCopy = page?.kind === 'app'
  const canConnect =
    canWrite && !!database && !database.external && !database.provision_state

  return React.useMemo(
    () =>
      buildItemContextItems({
        app: appName
          ? { name: appName, pinned: appPinned, url, offerCopy }
          : undefined,
        database: dbName
          ? {
              name: dbName,
              canConnect,
              canVerify: canWrite && restoreId !== undefined,
            }
          : undefined,
        labels: {
          pin: tApp('pin'),
          unpin: tApp('unpin'),
          open: tApp('open'),
          copy: tApp('copyUrl'),
          connect: tDb('appCta'),
          verify: tVerify('again'),
          verifyKeywords: tRestore('header'),
        },
        togglePin: (name) => toggle(appPagePath(name), name),
        openUrl: (u) => window.open(u, '_blank', 'noopener,noreferrer'),
        copyUrl: (u) =>
          void copyText(u, undefined, {
            title: tPalette('nodeActions.copied'),
          }),
        connect: (name) =>
          void navigate({
            to: '/databases/$name/overview',
            params: { name },
            search: { dialog: 'connect-app' },
          }),
        verify: () => {
          verifyRestore(undefined, {
            onSuccess: () =>
              toast.add({ title: tVerify('verifying'), type: 'success' }),
            onError: (error) =>
              toast.add({ title: error.message, type: 'error' }),
          })
        },
      }),
    [
      appName,
      appPinned,
      url,
      offerCopy,
      dbName,
      canConnect,
      canWrite,
      restoreId,
      tApp,
      tDb,
      tVerify,
      tRestore,
      tPalette,
      navigate,
      verifyRestore,
      toggle,
    ],
  )
}

// ref: d8fc029f1a6a
