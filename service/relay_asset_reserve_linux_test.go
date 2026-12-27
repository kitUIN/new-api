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
	var st unix.Stat_t
	require.NoError(t, unix.Fstat(int(f.Fd()), &st))
	require.EqualValues(t, capacity, st.Size)
	require.GreaterOrEqual(t, st.Blocks*512, int64(capacity))
}

func TestRelayAssetFileAllocationError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assets.bin")
	require.NoError(t, os.WriteFile(path, []byte("old image"), 0600))
	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close()
	// A real allocation failure must not trigger a full-file rewrite.
	err = reserveRelayAssetFile(f, 4096)
	require.ErrorIs(t, err, unix.EBADF)
	var syscallErr *os.SyscallError
	require.ErrorAs(t, err, &syscallErr)
	require.Equal(t, "fallocate", syscallErr.Syscall)
}
