//go:build !darwin

package main

import "io"

type autostartHost struct{}

func systemAutostartHost() autostartHost { return autostartHost{} }

func (e *vmEnv) autostartOn() bool { return false }

func (e *vmEnv) removeAutostart() (bool, error) { return false, nil }

func (e *vmEnv) autostart(string, autostartHost, io.Writer) error { return errVMUnsupported }

// ref: 25e53eebb59e

func loginItemBroken() string { return "" }
