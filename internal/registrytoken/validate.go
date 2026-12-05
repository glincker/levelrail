package registrytoken

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

var acrHostPattern = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+azurecr\.(io|cn|us)$`)

var awsRegionPattern = regexp.MustCompile(`^[a-z]{2,4}(-[a-z]+)+-[0-9]{1,2}$`)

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
	// Non-ASCII is refused first because lowercasing can fold it into ASCII.
	ascii := strings.IndexFunc(host, func(r rune) bool { return r > unicode.MaxASCII }) < 0
	if !ascii || len(host) > 253 || !acrHostPattern.MatchString(strings.ToLower(host)) {
		return fmt.Errorf("registrytoken: acr: registry host must be an Azure Container Registry address such as myregistry.azurecr.io (azurecr.io, azurecr.cn or azurecr.us; no scheme, port or path)")
	}
	return nil
}

// ValidateConfig checks a preset's settings before they are saved or used.
func ValidateConfig(preset string, cfg Config) error {
	switch {
	case preset == PresetACR:
		return ValidateACRHost(cfg.RegistryHost)
	// An empty ECR region falls back to the cloud connection's, checked at mint.
	case preset == PresetECR && cfg.Region != "":
		return ValidateAWSRegion(cfg.Region)
	}
	return nil
}
