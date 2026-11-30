import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import nodesEn from '../../locales/en/nodes.json'
import type { NodeResource } from '../../types/nodeDetail'
import { NodePlatformCard } from './NodePlatformCard'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['nodes'],
  defaultNS: 'nodes',
  resources: { en: { nodes: nodesEn } },
  interpolation: { escapeValue: false },
})

function nodeOn(os: string): NodeResource {
  return {
    id: 'nd_1',
    name: 'node-1',
    status: 'online',
    schedulable: true,
    accepts_app_workloads: true,
    accepts_build_workloads: false,
    created_at: '2026-11-30T00:00:00Z',
    is_local: false,
    agent: {
      os,
      arch: 'amd64',
      runtime_kind: 'docker-desktop',
      outdated: false,
      control_plane_version: '1.6.0',
    },
  }
}

function renderCard(node: NodeResource) {
  return render(
    <I18nextProvider i18n={testI18n}>
      <NodePlatformCard node={node} />
    </I18nextProvider>,
  )
}

describe('NodePlatformCard', () => {
  it('shows OS, runtime and the limits notice for a Windows node', () => {
    renderCard(nodeOn('windows'))
    expect(screen.getByText('windows/amd64')).toBeInTheDocument()
    expect(screen.getByText('docker-desktop')).toBeInTheDocument()
    expect(screen.getByRole('alert')).toHaveTextContent(
      'Limits on Windows nodes',
    )
    expect(screen.getAllByRole('listitem')).toHaveLength(5)
    expect(
      screen.getByText('The mesh is not available yet.'),
    ).toBeInTheDocument()
  })

  it('hides the limits notice for a Linux node', () => {
    renderCard(nodeOn('linux'))
    expect(screen.getByText('linux/amd64')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(
      screen.queryByText('Limits on Windows nodes'),
    ).not.toBeInTheDocument()
  })
})
