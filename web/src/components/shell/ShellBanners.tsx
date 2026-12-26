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
import { UpgradeOutcomeToast } from '../settings/updates/UpgradeOutcomeToast'
import { UpgradeNotice } from './UpgradeNotice'
import { VacationBanner } from './VacationBanner'

// Sources for the banner slot. Order here means nothing: priority lives in banners/bannerRegistry.
export default function ShellBanners() {
  return (
    <>
      <EmergencyLockBanner />
      <SessionExpiryBanner />
      <DeviceLoginBanner />
      <SignInRequestsBanner />
      <RestartBanner />
      <UpgradeNotice />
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
