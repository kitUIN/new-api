package service

import "os"

// Truncate alone would leave holes in new or partially allocated caches.
func writeRelayAssetZeros(f *os.File, capacity int64) error {
	block := make([]byte, 1<<20)
	for offset := int64(0); offset < capacity; {
		next := min(int64(len(block)), capacity-offset)
		if _, err := f.WriteAt(block[:next], offset); err != nil {
			return err
		}
		offset += next
	}
	return syncRelayAssetFile(f, capacity)
}

func syncRelayAssetFile(f *os.File, capacity int64) error {
	// Both allocation methods can extend the file but won't shrink it.
	if err := f.Truncate(capacity); err != nil {
		return err
	}
	return f.Sync()
}
