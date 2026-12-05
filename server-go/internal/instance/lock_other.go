//go:build !linux && !darwin

package instance

import "errors"

func Lock(string) (func() error, error) {
	return nil, errors.New("RICHME server supports Linux and macOS")
}
