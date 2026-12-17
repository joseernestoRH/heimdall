package runtime

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
)

// ErrUsage is returned when the process was asked for help.
var ErrUsage = errors.New("usage")

// Config is the agent process configuration.
type Config struct {
	Server         string
	IdentityDir    string
	PolicyPath     string
	CAFile         string
	Token          string
	RenewThreshold float64
}

// Usage is the flag help text.
func Usage() string {
	return `heimdall-agent runs an outbound private monitoring agent.

Flags (environment overrides when the flag is empty):
  -server host:port       control-plane gRPC address (HEIMDALL_AGENT_SERVER, HEIMDALL_AGENT_GRPC_ADDR)
  -identity-dir path      client key and certificate directory (HEIMDALL_AGENT_STATE_DIR, HEIMDALL_AGENT_IDENTITY_DIR)
  -policy path            local destination policy file (HEIMDALL_AGENT_POLICY_FILE, HEIMDALL_AGENT_POLICY)
  -ca-file path           trust bundle for the control plane (HEIMDALL_AGENT_CA_FILE, HEIMDALL_AGENT_CA)
  -token value            one-time enrollment token (HEIMDALL_AGENT_ENROLLMENT_TOKEN, HEIMDALL_AGENT_TOKEN)
  -token-file path        file containing the one-time enrollment token (HEIMDALL_AGENT_TOKEN_FILE)
  -renew-threshold float  fraction of leaf lifetime after which to renew (HEIMDALL_AGENT_RENEW_THRESHOLD, default 0.66)
`
}

// ParseConfig reads flags and environment. Flags win when non-empty.
func ParseConfig(args []string, getenv func(string) string) (Config, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	fs := flag.NewFlagSet("heimdall-agent", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	server := fs.String("server", "", "control-plane gRPC host:port")
	identityDir := fs.String("identity-dir", "", "directory for the agent key and certificate")
	policyPath := fs.String("policy", "", "local destination policy file")
	caFile := fs.String("ca-file", "", "PEM trust bundle for the control plane")
	token := fs.String("token", "", "one-time enrollment token")
	tokenFile := fs.String("token-file", "", "file containing the one-time enrollment token")
	threshold := fs.String("renew-threshold", "", "fraction of certificate lifetime before renewal")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return Config{}, fmt.Errorf("%w\n%s", ErrUsage, Usage())
		}
		return Config{}, err
	}

	cfg := Config{
		Server:      first(*server, getenv, "HEIMDALL_AGENT_SERVER", "HEIMDALL_AGENT_GRPC_ADDR", "127.0.0.1:9443"),
		IdentityDir: first(*identityDir, getenv, "HEIMDALL_AGENT_STATE_DIR", "HEIMDALL_AGENT_IDENTITY_DIR", "/var/lib/heimdall-agent"),
		PolicyPath:  first(*policyPath, getenv, "HEIMDALL_AGENT_POLICY_FILE", "HEIMDALL_AGENT_POLICY", "/etc/heimdall/config/policy.json"),
		CAFile:      first(*caFile, getenv, "HEIMDALL_AGENT_CA_FILE", "HEIMDALL_AGENT_CA"),
	}
	if _, _, err := net.SplitHostPort(cfg.Server); err != nil {
		return Config{}, fmt.Errorf("agent server address: %w", err)
	}
	if cfg.IdentityDir == "" || cfg.PolicyPath == "" {
		return Config{}, errors.New("identity directory and policy file are required")
	}
	if cfg.CAFile == "" {
		return Config{}, errors.New("trust CA file is required (HEIMDALL_AGENT_CA_FILE)")
	}
	thresholdRaw := first(*threshold, getenv, "HEIMDALL_AGENT_RENEW_THRESHOLD")
	parsed, err := parseThreshold(thresholdRaw)
	if err != nil {
		return Config{}, err
	}
	cfg.RenewThreshold = parsed

	switch {
	case *token != "":
		cfg.Token = strings.TrimSpace(*token)
	case *tokenFile != "":
		tok, err := readTokenFile(*tokenFile)
		if err != nil {
			return Config{}, err
		}
		cfg.Token = tok
	default:
		if envTok := strings.TrimSpace(getenv("HEIMDALL_AGENT_ENROLLMENT_TOKEN")); envTok != "" {
			cfg.Token = envTok
		} else if envTok := strings.TrimSpace(getenv("HEIMDALL_AGENT_TOKEN")); envTok != "" {
			cfg.Token = envTok
		} else if path := strings.TrimSpace(getenv("HEIMDALL_AGENT_TOKEN_FILE")); path != "" {
			tok, err := readTokenFile(path)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					break
				}
				return Config{}, err
			}
			cfg.Token = tok
		}
	}
	if strings.ContainsAny(cfg.Token, "\r\n") {
		return Config{}, errors.New("enrollment token is invalid")
	}
	return cfg, nil
}

func first(flagValue string, getenv func(string) string, keys ...string) string {
	if v := strings.TrimSpace(flagValue); v != "" {
		return v
	}
	var def string
	if len(keys) > 0 && !strings.HasPrefix(keys[len(keys)-1], "HEIMDALL_") && !strings.Contains(keys[len(keys)-1], "_") {
		def = keys[len(keys)-1]
		keys = keys[:len(keys)-1]
	}
	for _, key := range keys {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
	}
	return def
}

func parseThreshold(raw string) (float64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DefaultRenewThreshold, nil
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v <= 0 || v >= 1 {
		return 0, errors.New("renew threshold must be between 0 and 1")
	}
	return v, nil
}

func readTokenFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("read enrollment token: %w", err)
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil {
		return "", fmt.Errorf("read enrollment token: %w", err)
	}
	if len(raw) > 4096 {
		return "", errors.New("enrollment token file is too large")
	}
	return strings.TrimSpace(string(raw)), nil
}
