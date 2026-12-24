import { AnnouncementBanner } from '../announcements/AnnouncementBanner'
import { DeviceLoginBanner } from '../attention/DeviceLoginBanner'
import { SignInRequestsBanner } from '../attention/SignInRequestsBanner'
import { AccountRecoveryBanner } from '../security/AccountRecoveryBanner'
import { EmergencyLockBanner } from '../security/EmergencyLockBanner'
import { LocalModeBanner } from '../LocalModeBanner'
import { RestartBanner } from '../RestartBanner'
import { SessionExpiryBanner } from '../sessionPolicy/SessionExpiryBanner'
import { DomainMaintenanceBanner } from '../maintenance/DomainMaintenanceBanner'
import { MaintenanceBanner } from '../maintenance/MaintenanceBanner'
import { UpgradeGlobalBar } from '../settings/updates/UpgradeGlobalBar'
import { UpgradeOutcomeToast } from '../settings/updates/UpgradeOutcomeToast'
import { VacationBanner } from './VacationBanner'

// Most urgent first: phones show only the first one that renders.
export default function ShellBanners() {
  return (
    <>
      <EmergencyLockBanner />
      <SessionExpiryBanner />
      <DeviceLoginBanner />
      <SignInRequestsBanner />
      <RestartBanner />
      <UpgradeGlobalBar />
      <UpgradeOutcomeToast />
      <AccountRecoveryBanner />
      <MaintenanceBanner />
      <DomainMaintenanceBanner />
      <LocalModeBanner />
      <VacationBanner />
      <AnnouncementBanner />
    </>
  )
}
