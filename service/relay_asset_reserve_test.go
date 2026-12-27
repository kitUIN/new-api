package service

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRelayAssetFileResetAndResize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assets.bin")
	const size = 1<<20 + 17 // Also exercise a partial final block.
	for _, capacity := range []int64{size, size, size * 2, size / 2} {
		f, err := openRelayAssetFile(path, capacity)
		require.NoError(t, err)
		info, err := f.Stat()
		require.NoError(t, err)
		require.Equal(t, capacity, info.Size())

		data := make([]byte, capacity)
		_, err = f.ReadAt(data, 0)
		require.NoError(t, err)
		require.True(t, bytes.Equal(data, make([]byte, capacity)), "stale cache contents at size %d", capacity)

		_, err = f.WriteAt([]byte("old image"), 0)
		require.NoError(t, err)
		_, err = f.WriteAt([]byte{1}, capacity-1)
		require.NoError(t, err)
		require.NoError(t, f.Close())
	}
}

func TestRelayAssetFileLockBeforeReset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assets.bin")
	f, err := openRelayAssetFile(path, 4096)
	require.NoError(t, err)
	defer f.Close()
	want := []byte("leased image")
	_, err = f.WriteAt(want, 1024)
	require.NoError(t, err)

	other, err := openRelayAssetFile(path, 512)
	if err == nil {
		other.Close()
		t.Fatal("second owner acquired the cache file")
	}
	got := make([]byte, len(want))
	_, err = f.ReadAt(got, 1024)
	require.NoError(t, err)
	require.Equal(t, want, got)
}
