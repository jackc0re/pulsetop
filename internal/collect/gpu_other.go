//go:build !windows

package collect

import "errors"

func openNVML() (nvmlAPI, error) {
	return nil, errors.New("NVML unavailable on this platform")
}
