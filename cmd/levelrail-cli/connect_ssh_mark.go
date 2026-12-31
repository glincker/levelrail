package main

import (
	"errors"

	"github.com/glincker/levelrail/internal/apiclient"
)

// markSSHProfile records that the saved sign-in belongs to a tunnel, so it is never sent without one.
func markSSHProfile(prog, profile string) error {
	// ref: 3f2a70743a1b
	creds, err := readCredentialsFile(prog, profile)
	if err != nil {
		return err
	}
	if creds.Token == "" {
		return errors.New("no sign-in was saved")
	}
	creds.SSHTunnel = apiclient.SSHTunnelOn
	return writeCredentialsFile(prog, profile, creds)
}
