// Deliberate exceptions, each rotating an action arrow or a determinate ring. Waits use LevelrailLoader or SpinIcon.
export const SPIN_ALLOWLIST: Readonly<Record<string, string>> = {
  'components/AddDomainsDialog.tsx': 'refresh arrow while a DNS check runs',
  'components/DeployPreviewThumb.tsx':
    'refresh arrow while a preview capture runs',
  'components/DomainDnsCheck.tsx': 'refresh arrow on the recheck button',
  'components/GitRepoListPicker.tsx':
    'refresh arrow on the repo list refresh button',
  'components/IngressConnectivityCard.tsx':
    'refresh arrow on the recheck button',
  'components/doctor/ReachabilityCard.tsx':
    'refresh arrow on the recheck button',
  'components/domains/DomainDetailPage.tsx':
    'refresh arrow on the recheck button',
  'components/domains/DomainDiagnosePanel.tsx':
    'refresh arrow on the recheck button',
  'components/domains/DomainReadinessSteps.tsx':
    'refresh arrow on the recheck button',
  'components/domains/DomainStepper.tsx': 'refresh arrow on the recheck button',
  'components/loadbalancer/LbHeader.tsx': 'refresh arrow on the check button',
  'components/settings/updates/SidebarUpgradeIndicator.tsx':
    'determinate progress ring, not a wait loader',
  'components/settings/updates/UpdateActionBar.tsx':
    'refresh arrow on the check now button',
  'components/settings/updates/UpdateStatusView.tsx':
    'refresh arrow on the check now button',
  'components/settings/updates/UpgradeGlobalBar.tsx':
    'refresh arrow in the upgrade bar',
  'components/shell/SidebarStatusBadge.tsx':
    'determinate progress ring, not a wait loader',
  'components/traffic/ResolverAnswers.tsx':
    'refresh arrow on the recheck button',
  'components/updateCenter/UpdateCenterPage.tsx':
    'refresh arrow on the check now button',
  'routes/settings/system-status.tsx': 'refresh arrow on the recheck button',
}

// ref: 9ac64e7db9b8
