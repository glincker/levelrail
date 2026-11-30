package runtimesettings

import "github.com/glincker/levelrail/internal/policy"

// Settings behind the require_image_signature deploy policy rule.
const (
	KeyPolicyImageSigners        = "policy.image_trusted_signers"
	KeyPolicySignatureTimeoutSec = "policy.image_signature_timeout_seconds"
	KeyPolicySignatureCacheMin   = "policy.image_signature_cache_minutes"
)

func init() {
	Register(Definition{
		Key: KeyPolicyImageSigners, Category: CategorySecurity, Kind: KindStringList, Default: "",
		Env: "APP_POLICY_IMAGE_TRUSTED_SIGNERS", Apply: ApplyLive, CheckItem: policy.CheckSignerItem,
		Title:       "Trusted image signers",
		Description: "Who may sign images the require_image_signature policy rule accepts. Each entry is key:<base64 DER ECDSA public key> or keyless:<https issuer>|<exact identity>. Identities are matched exactly. With the rule on and this list empty, every deploy is refused.",
	})
	Register(Definition{
		Key: KeyPolicySignatureTimeoutSec, Category: CategorySecurity, Kind: KindInt, Default: "15",
		Env: "APP_POLICY_IMAGE_SIGNATURE_TIMEOUT_SECONDS", Apply: ApplyLive,
		CheckValue:  intRangeCheck(2, 120),
		Title:       "Image signature check timeout (seconds)",
		Description: "How long one signature check may read the registry before the deploy is refused as unverifiable.",
	})
	Register(Definition{
		Key: KeyPolicySignatureCacheMin, Category: CategorySecurity, Kind: KindInt, Default: "10",
		Env: "APP_POLICY_IMAGE_SIGNATURE_CACHE_MINUTES", Apply: ApplyLive,
		CheckValue:  intRangeCheck(0, 1440),
		Title:       "Image signature verdict cache (minutes)",
		Description: "How long a verified or rejected verdict is reused for the same image digest and signer list. 0 checks on every deploy. Failed, unsigned, unreachable and timed out checks are never cached, so a fix takes effect on the next deploy.",
	})
}
