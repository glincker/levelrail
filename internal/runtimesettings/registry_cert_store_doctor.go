package runtimesettings

// KeyDoctorCertStoreMinFreeMB is the free space under which the doctor warns about the certificate store.
const KeyDoctorCertStoreMinFreeMB = "doctor.cert_store_min_free_mb"

func init() {
	Register(Definition{
		Key: KeyDoctorCertStoreMinFreeMB, Category: CategoryObservability, Kind: KindInt, Default: "200",
		Env: "APP_DOCTOR_CERT_STORE_MIN_FREE_MB", Apply: ApplyLive, CheckValue: intRangeCheck(0, 10_000_000),
		Title:       "Certificate store minimum free space (MB)",
		Description: "The doctor warns when the disk holding the certificate store has less free space than this, because a full disk stops certificate renewals. 0 turns the space check off. A change applies on the next doctor run.",
	})
}
