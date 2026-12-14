package config

import "testing"

func TestValidateDevOwnerAuthBinding(t *testing.T) {
	cases := []struct {
		name    string
		cfg     Config
		wantErr bool
	}{
		{name: "disabled_any_addr", cfg: Config{HTTPAddr: ":8080", DevOwnerAuth: false}, wantErr: false},
		{name: "enabled_loopback_ipv4", cfg: Config{HTTPAddr: "127.0.0.1:8080", DevOwnerAuth: true}, wantErr: false},
		{name: "enabled_localhost", cfg: Config{HTTPAddr: "localhost:9090", DevOwnerAuth: true}, wantErr: false},
		{name: "enabled_ipv6_loopback", cfg: Config{HTTPAddr: "[::1]:8080", DevOwnerAuth: true}, wantErr: false},
		{name: "enabled_all_interfaces", cfg: Config{HTTPAddr: ":8080", DevOwnerAuth: true}, wantErr: true},
		{name: "enabled_wildcard", cfg: Config{HTTPAddr: "0.0.0.0:8080", DevOwnerAuth: true}, wantErr: true},
		{name: "enabled_lan", cfg: Config{HTTPAddr: "192.168.1.10:8080", DevOwnerAuth: true}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cfg.ValidateDevOwnerAuthBinding()
			if tc.wantErr && err == nil {
				t.Fatal("expected error")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
