package main

import (
	"errors"

	"github.com/glincker/levelrail/internal/catalog"
)

var errNoHealthContract = errors.New("health contract: a template with a web domain must declare healthcheck")

// checkHealthContract holds legacy templates, which skip the submission rules, to a health probe too.
func checkHealthContract(m catalog.Manifest) error {
	if len(m.Domains) > 0 && m.Healthcheck == nil {
		return errNoHealthContract
	}
	return nil
}
