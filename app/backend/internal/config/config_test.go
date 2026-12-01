package config_test

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/config"
)

func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestLoadRejectsUnsafeListenerConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name string
		vars map[string]string
		want string
	}{
		{"development wildcard", map[string]string{"ARMADARR_DEV_LISTEN": "0.0.0.0:3000"}, "ARMADARR_DEV_LISTEN"},
		{"public wildcard", map[string]string{
			"ARMADARR_DEV_LISTEN": "127.0.0.1:0", "ARMADARR_PUBLIC_LISTEN": "[::]:3000",
			"ARMADARR_ACCESS_TEAM_DOMAIN": "https://team.cloudflareaccess.com", "ARMADARR_ACCESS_AUD": "armadarr",
		}, "ARMADARR_PUBLIC_LISTEN"},
		{"public without audience", map[string]string{
			"ARMADARR_DEV_LISTEN": "127.0.0.1:0", "ARMADARR_PUBLIC_LISTEN": "[::1]:3000",
			"ARMADARR_ACCESS_TEAM_DOMAIN": "https://team.cloudflareaccess.com",
		}, "ARMADARR_ACCESS_AUD"},
		{"non-HTTPS Access team domain", map[string]string{
			"ARMADARR_DEV_LISTEN": "127.0.0.1:0", "ARMADARR_PUBLIC_LISTEN": "[::1]:3000",
			"ARMADARR_ACCESS_TEAM_DOMAIN": "http://team.cloudflareaccess.com", "ARMADARR_ACCESS_AUD": "armadarr",
		}, "ARMADARR_ACCESS_TEAM_DOMAIN"},
		{"neither private transport", map[string]string{"PORT": "3000"}, "ARMADARR_DEV_LISTEN"},
		{"activation for another process", map[string]string{
			"ARMADARR_ADMIN_HOST": "armadarr.home",
			"LISTEN_PID":          strconv.Itoa(os.Getpid() + 1), "LISTEN_FDS": "1", "LISTEN_FDNAMES": "private",
		}, "LISTEN_PID"},
		{"wrong socket name", map[string]string{
			"ARMADARR_ADMIN_HOST": "armadarr.home",
			"LISTEN_PID":          strconv.Itoa(os.Getpid()), "LISTEN_FDS": "1", "LISTEN_FDNAMES": "other",
		}, "LISTEN_FDNAMES"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := config.Load(env(tc.vars))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load error = %v, want an error naming %s", err, tc.want)
			}
		})
	}
}
