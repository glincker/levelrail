package registrytoken

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

var acrHostPattern = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+azurecr\.(io|cn|us)$`)

var awsRegionPattern = regexp.MustCompile(`^[a-z]{2,4}(-[a-z]+)+-[0-9]{1,2}$`)

var ecrHostPattern = regexp.MustCompile(`^[0-9]{12}\.dkr[.-]ecr(-fips)?\.[a-z]{2,4}(-[a-z]+)+-[0-9]{1,2}\.(amazonaws\.com(\.cn)?|amazonaws\.eu|on\.aws)$`)

var garHostPattern = regexp.MustCompile(`^([a-z0-9]+(-[a-z0-9]+)*-docker\.pkg\.dev|((us|eu|asia)\.)?gcr\.io)$`)

var garLocationPattern = regexp.MustCompile(`^[a-z]+(-[a-z]+[0-9]{0,2})*$`)

// ValidateECRHost accepts only a bare private ECR registry host name.
func ValidateECRHost(host string) error {
	if !matchHost(ecrHostPattern, host) {
		return fmt.Errorf("registrytoken: ecr: registry host must be an ECR address such as 123456789012.dkr.ecr.us-east-1.amazonaws.com (no scheme, port or path)")
	}
	return nil
}

// ValidateGARHost accepts only a bare Artifact Registry or gcr.io host name.
func ValidateGARHost(host string) error {
	if !matchHost(garHostPattern, host) {
		return fmt.Errorf("registrytoken: artifact registry: registry host must be an address such as us-docker.pkg.dev or gcr.io (no scheme, port or path)")
	}
	return nil
}

// ValidateGARLocation accepts only a location code, since it becomes part of the host name.
func ValidateGARLocation(location string) error {
	if len(location) > 32 || !garLocationPattern.MatchString(location) {
		return fmt.Errorf("registrytoken: artifact registry: region must be a location code such as us or europe-west1")
	}
	return nil
}

// Non-ASCII is refused first because lowercasing can fold it into ASCII.
func matchHost(pattern *regexp.Regexp, host string) bool {
	ascii := strings.IndexFunc(host, func(r rune) bool { return r > unicode.MaxASCII }) < 0
	return ascii && len(host) <= 253 && pattern.MatchString(strings.ToLower(host))
}

// ValidateAWSRegion accepts only a region code such as us-east-1.
func ValidateAWSRegion(region string) error {
	// ref: a2d37e5d4b74
	if len(region) > 32 || !awsRegionPattern.MatchString(region) {
		return fmt.Errorf("registrytoken: ecr: region must be an AWS region code such as us-east-1")
	}
	return nil
}

// ValidateACRHost accepts only a bare Azure Container Registry host name.
func ValidateACRHost(host string) error {
	if !matchHost(acrHostPattern, host) {
		return fmt.Errorf("registrytoken: acr: registry host must be an Azure Container Registry address such as myregistry.azurecr.io (azurecr.io, azurecr.cn or azurecr.us; no scheme, port or path)")
	}
	return nil
}

// ValidateConfig checks a preset's settings before they are saved or used.
// Empty optional settings fall back to provider defaults, checked at mint.
func ValidateConfig(preset string, cfg Config) error {
	switch preset {
	case PresetACR:
		return ValidateACRHost(cfg.RegistryHost)
	case PresetECR:
		return validateOptional(cfg, ValidateECRHost, ValidateAWSRegion)
	case PresetArtifactRegistry:
		return validateOptional(cfg, ValidateGARHost, ValidateGARLocation)
	}
	return nil
}

func validateOptional(cfg Config, host, region func(string) error) error {
	if cfg.RegistryHost != "" {
		if err := host(cfg.RegistryHost); err != nil {
			return err
		}
	}
	if cfg.Region != "" {
		return region(cfg.Region)
	}
	return nil
}
