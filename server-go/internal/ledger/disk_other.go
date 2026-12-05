//go:build !linux && !darwin

package ledger

import "errors"

func diskAvailable(string) (uint64, error) {
	return 0, errors.New("disk monitoring requires Linux or macOS")
}
