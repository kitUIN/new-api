package bootstrap

import "testing"

func TestPprofListenAddr(t *testing.T) {
	for _, tc := range []struct {
		name, enabled, addr, want string
	}{
		{"disabled by default", "", "", ""},
		{"address alone does not enable pprof", "", "127.0.0.1:9005", ""},
		{"disabled explicitly", "false", "127.0.0.1:9005", ""},
		{"loopback by default", "true", "", "127.0.0.1:8005"},
		{"blank address", "true", "  ", "127.0.0.1:8005"},
		{"custom address", "true", " [::1]:9005 ", "[::1]:9005"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ENABLE_PPROF", tc.enabled)
			t.Setenv("PPROF_ADDR", tc.addr)
			if got := pprofListenAddr(); got != tc.want {
				t.Fatalf("pprofListenAddr() = %q, want %q", got, tc.want)
			}
		})
	}
}
