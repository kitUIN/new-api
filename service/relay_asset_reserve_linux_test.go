package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestRelayAssetFileReservesExistingSparseFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assets.bin")
	const capacity = 2 << 20
	// A previous interrupted initialization may have left only the logical size.
	require.NoError(t, os.WriteFile(path, nil, 0600))
	require.NoError(t, os.Truncate(path, capacity))

	f, err := openRelayAssetFile(path, capacity)
	require.NoError(t, err)
	defer f.Close()
	requireRelayAssetAllocation(t, f, capacity)
}

func requireRelayAssetAllocation(t *testing.T, f *os.File, capacity int64) {
	t.Helper()
	var st unix.Stat_t
	require.NoError(t, unix.Fstat(int(f.Fd()), &st))
	require.Equal(t, capacity, st.Size)
	require.GreaterOrEqual(t, st.Blocks*512, capacity)
}

func TestRelayAssetFileWriteFallback(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fsType uint32
		err    error // nil means fallocate must not be called.
	}{
		{"denied", unix.EXT4_SUPER_MAGIC, unix.EPERM},
		{"unsupported", unix.EXT4_SUPER_MAGIC, unix.EOPNOTSUPP},
		{"cifs", unix.CIFS_SUPER_MAGIC, nil},
		{"smb2", unix.SMB2_SUPER_MAGIC, nil},
		{"smb", unix.SMB_SUPER_MAGIC, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, err := os.CreateTemp(t.TempDir(), "assets")
			require.NoError(t, err)
			defer f.Close()
			const capacity = 1<<20 + 17
			_, err = f.WriteAt([]byte("old image"), capacity-3)
			require.NoError(t, err)

			called := false
			err = reserveRelayAssetFileOnFS(f, capacity, tc.fsType, func(int, uint32, int64, int64) error {
				called = true
				return tc.err
			})
			require.NoError(t, err)
			require.Equal(t, tc.err != nil, called)
			requireRelayAssetAllocation(t, f, capacity)
			var tail [3]byte
			_, err = f.ReadAt(tail[:], capacity-3)
			require.NoError(t, err)
			require.Zero(t, tail)
		})
	}
}

func TestRelayAssetFileAllocationError(t *testing.T) {
	for _, errno := range []unix.Errno{unix.ENOSPC, unix.EDQUOT, unix.EIO} {
		t.Run(errno.Error(), func(t *testing.T) {
			f, err := os.CreateTemp(t.TempDir(), "assets")
			require.NoError(t, err)
			defer f.Close()
			err = reserveRelayAssetFileOnFS(f, 4096, unix.EXT4_SUPER_MAGIC, func(int, uint32, int64, int64) error {
				return errno
			})
			require.ErrorIs(t, err, errno)
			var syscallErr *os.SyscallError
			require.ErrorAs(t, err, &syscallErr)
			require.Equal(t, "fallocate", syscallErr.Syscall)
			info, err := f.Stat()
			require.NoError(t, err)
			require.Zero(t, info.Size())
		})
	}
}

func TestRelayAssetFileReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assets.bin")
	require.NoError(t, os.WriteFile(path, []byte("old image"), 0600))
	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close()
	require.ErrorIs(t, reserveRelayAssetFile(f, 4096), unix.EBADF)

	// If fallocate is blocked, the write error must still reach the caller.
	err = reserveRelayAssetFileOnFS(f, 4096, unix.EXT4_SUPER_MAGIC, func(int, uint32, int64, int64) error {
		return unix.EPERM
	})
	require.ErrorIs(t, err, unix.EBADF)
}
