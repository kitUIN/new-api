//go:build !linux

package service

import "os"

func reserveRelayAssetFile(f *os.File, capacity int64) error {
	return writeRelayAssetZeros(f, capacity)
}
