package runtimesettings

// KeyDoctorSecretRefMax caps how many references the doctor resolves in one run.
const KeyDoctorSecretRefMax = "doctor.secret_ref_max_checks"

func init() {
	Register(Definition{
		Key: KeyDoctorSecretRefMax, Category: CategorySecurity, Kind: KindInt, Default: "50",
		Env: "APP_DOCTOR_SECRET_REF_MAX_CHECKS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 500),
		Title:       "Secret references checked by the doctor",
		Description: "The doctor resolves up to this many distinct secret references from app environments and warns when one is denied, not found or unavailable. Only the state is reported, never a value. 0 turns the check off.",
	})
}
