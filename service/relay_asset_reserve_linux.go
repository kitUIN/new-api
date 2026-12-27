package service

import (
	"os"

	"golang.org/x/sys/unix"
)

func reserveRelayAssetFile(f *os.File, capacity int64) error {
	// ZERO_RANGE reserves holes and resets old data using unwritten extents
	// on filesystems such as ext4, without filling the page cache on startup.
	fd := int(f.Fd())
	for {
		err := unix.Fallocate(fd, unix.FALLOC_FL_ZERO_RANGE, 0, capacity)
		switch err {
		case unix.EINTR:
			continue
		case nil:
			return syncRelayAssetFile(f, capacity)
		case unix.ENOSYS, unix.EOPNOTSUPP, unix.EINVAL:
			// Older kernels and some filesystems lack ZERO_RANGE support.
			if err := writeRelayAssetZeros(f, capacity); err != nil {
				return err
			}
			// Only clean pages can be discarded. The hint is best effort.
			_ = unix.Fadvise(fd, 0, 0, unix.FADV_DONTNEED)
			return nil
		default:
			return os.NewSyscallError("fallocate", err)
		}
	}
}
