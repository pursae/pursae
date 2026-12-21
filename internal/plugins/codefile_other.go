//go:build !linux

package plugins

import (
	"errors"

	"github.com/tetratelabs/wazero/api"
)

var errNoCodeFile = errors.New("machine code stays in memory")

func fileBackCode(api.Module, string) error { return errNoCodeFile }
