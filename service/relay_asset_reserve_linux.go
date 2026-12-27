package service

import (
	"os"

	"golang.org/x/sys/unix"
)

func reserveRelayAssetFile(f *os.File, capacity int64) error {
	fd := int(f.Fd())
	var fs unix.Statfs_t
	for {
		switch err := unix.Fstatfs(fd, &fs); err {
		case unix.EINTR:
			continue
		case nil:
			return reserveRelayAssetFileOnFS(f, capacity, uint32(fs.Type), unix.Fallocate)
		case unix.EPERM, unix.EACCES, unix.ENOSYS, unix.EOPNOTSUPP:
			// Use ordinary writes if the filesystem cannot be identified.
			return writeRelayAssetZerosAndDropPages(f, capacity)
		default:
			return os.NewSyscallError("fstatfs", err)
		}
	}
}

func reserveRelayAssetFileOnFS(f *os.File, capacity int64, fsType uint32,
	fallocate func(fd int, mode uint32, off, length int64) error,
) error {
	// SMB maps ZERO_RANGE to FSCTL_SET_ZERO_DATA, which can deallocate
	// sparse ranges. The client may also estimate st_blocks from file size.
	switch fsType {
	case unix.CIFS_SUPER_MAGIC, unix.SMB2_SUPER_MAGIC, unix.SMB_SUPER_MAGIC:
		return writeRelayAssetZerosAndDropPages(f, capacity)
	}

	// On filesystems such as ext4, ZERO_RANGE reserves holes and clears
	// old data without filling the page cache on startup.
	fd := int(f.Fd())
	for {
		switch err := fallocate(fd, unix.FALLOC_FL_ZERO_RANGE, 0, capacity); err {
		case unix.EINTR:
			continue
		case nil:
			return syncRelayAssetFile(f, capacity)
		case unix.ENOSYS, unix.EOPNOTSUPP, unix.EINVAL, unix.EPERM:
			// A sandbox can deny fallocate while still permitting writes.
			return writeRelayAssetZerosAndDropPages(f, capacity)
		default:
			return os.NewSyscallError("fallocate", err)
		}
	}
}

func writeRelayAssetZerosAndDropPages(f *os.File, capacity int64) error {
	if err := writeRelayAssetZeros(f, capacity); err != nil {
		return err
	}
	// Only clean pages can be discarded. The hint is best effort.
	_ = unix.Fadvise(int(f.Fd()), 0, 0, unix.FADV_DONTNEED)
	return nil
}
