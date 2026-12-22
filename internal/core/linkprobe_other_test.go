//go:build !linux && !windows

package core_test

import "github.com/glincker/levelrail/internal/core/fakecore"

func probeCage(*fakecore.Link) {}
