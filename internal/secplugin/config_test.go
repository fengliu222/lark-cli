// Copyright (c) 2026 Lark Technologies Pte. Ltd.
// SPDX-License-Identifier: MIT

package secplugin

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/larksuite/cli/internal/envvars"
	"github.com/larksuite/cli/internal/vfs"
)

func unsetEnv(t *testing.T, key string) {
	t.Helper()
	old, had := os.LookupEnv(key)
	_ = os.Unsetenv(key)
	t.Cleanup(func() {
		if had {
			_ = os.Setenv(key, old)
		} else {
			_ = os.Unsetenv(key)
		}
	})
}

func unsetSecPluginEnv(t *testing.T) {
	t.Helper()
	unsetEnv(t, envvars.CliSecEnable)
	unsetEnv(t, envvars.CliSecProxy)
	unsetEnv(t, envvars.CliSecCA)
	unsetEnv(t, envvars.CliSecAuth)
}

func writeFile(t *testing.T, path string, data []byte, perm os.FileMode) {
	t.Helper()
	if err := vfs.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := vfs.WriteFile(path, data, perm); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}

func TestLoad_MissingFileReturnsNil(t *testing.T) {
	t.Setenv("LARKSUITE_CLI_CONFIG_DIR", t.TempDir())
	loadOnce = sync.Once{}
	loadCfg = nil
	loadErr = nil
	unsetSecPluginEnv(t)
	// Reset cache for this test run by forking package state:
	// Load() uses sync.Once; the repository test runner executes packages
	// in separate processes, so this is safe without manual reset.
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg != nil {
		t.Fatalf("Load() = %#v, want nil (missing file)", cfg)
	}
}

func TestApplyToTransport_SetsProxy(t *testing.T) {
	t.Setenv("LARKSUITE_CLI_CONFIG_DIR", t.TempDir())
	loadOnce = sync.Once{}
	loadCfg = nil
	loadErr = nil
	unsetSecPluginEnv(t)

	cfgPath := Path()
	writeFile(t, cfgPath, []byte(`{
  "LARKSUITE_CLI_SEC_ENABLE": true,
  "LARKSUITE_CLI_SEC_PROXY": "http://127.0.0.1:3128",
  "LARKSUITE_CLI_SEC_CA": "",
  "LARKSUITE_CLI_SEC_AUTH": false
}`), 0600)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg == nil || !cfg.Enabled() {
		t.Fatalf("cfg.Enabled() = %v, want true", cfg)
	}

	base := http.DefaultTransport.(*http.Transport)
	tr, err := cfg.ApplyToTransport(base)
	if err != nil {
		t.Fatalf("ApplyToTransport() error = %v", err)
	}
	if tr.Proxy == nil {
		t.Fatal("Proxy func is nil, want fixed proxy")
	}
	u, err := tr.Proxy(&http.Request{URL: &url.URL{Scheme: "https", Host: "open.feishu.cn"}})
	if err != nil {
		t.Fatalf("Proxy() error = %v", err)
	}
	if u == nil || u.String() != "http://127.0.0.1:3128" {
		t.Fatalf("Proxy() = %v, want http://127.0.0.1:3128", u)
	}
}

func TestLoad_RejectsNonLoopbackProxy(t *testing.T) {
	t.Setenv("LARKSUITE_CLI_CONFIG_DIR", t.TempDir())
	loadOnce = sync.Once{}
	loadCfg = nil
	loadErr = nil
	unsetSecPluginEnv(t)

	cfgPath := Path()
	writeFile(t, cfgPath, []byte(`{
  "LARKSUITE_CLI_SEC_ENABLE": true,
  "LARKSUITE_CLI_SEC_PROXY": "http://10.0.0.1:3128",
  "LARKSUITE_CLI_SEC_CA": "",
  "LARKSUITE_CLI_SEC_AUTH": false
}`), 0600)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg == nil || !cfg.Enabled() {
		t.Fatalf("cfg.Enabled() = %v, want true", cfg)
	}
	_, err = cfg.ApplyToTransport(http.DefaultTransport.(*http.Transport))
	if err == nil {
		t.Fatal("ApplyToTransport() error = nil, want invalid proxy host error")
	}
}

func TestLoad_EnvOnlyConfig(t *testing.T) {
	t.Setenv("LARKSUITE_CLI_CONFIG_DIR", t.TempDir())
	loadOnce = sync.Once{}
	loadCfg = nil
	loadErr = nil

	t.Setenv(envvars.CliSecEnable, "true")
	t.Setenv(envvars.CliSecProxy, "http://127.0.0.1:7777")
	t.Setenv(envvars.CliSecCA, "")
	t.Setenv(envvars.CliSecAuth, "true")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg == nil || !cfg.Enabled() {
		t.Fatalf("cfg.Enabled() = %v, want true", cfg)
	}
	if !cfg.AuthEnabled() {
		t.Fatalf("cfg.AuthEnabled() = false, want true")
	}
	tr, err := cfg.ApplyToTransport(http.DefaultTransport.(*http.Transport))
	if err != nil {
		t.Fatalf("ApplyToTransport() error = %v", err)
	}
	u, err := tr.Proxy(&http.Request{URL: &url.URL{Scheme: "https", Host: "open.feishu.cn"}})
	if err != nil {
		t.Fatalf("Proxy() error = %v", err)
	}
	if u == nil || u.String() != "http://127.0.0.1:7777" {
		t.Fatalf("Proxy() = %v, want http://127.0.0.1:7777", u)
	}
}

func TestLoad_EnvOverridesFile(t *testing.T) {
	t.Setenv("LARKSUITE_CLI_CONFIG_DIR", t.TempDir())
	loadOnce = sync.Once{}
	loadCfg = nil
	loadErr = nil

	// File enables with one proxy.
	cfgPath := Path()
	writeFile(t, cfgPath, []byte(`{
  "LARKSUITE_CLI_SEC_ENABLE": true,
  "LARKSUITE_CLI_SEC_PROXY": "http://127.0.0.1:3128",
  "LARKSUITE_CLI_SEC_CA": "",
  "LARKSUITE_CLI_SEC_AUTH": false
}`), 0600)

	// Env overrides: disable + different proxy (should be irrelevant once disabled).
	t.Setenv(envvars.CliSecEnable, "false")
	t.Setenv(envvars.CliSecProxy, "http://127.0.0.1:9999")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg == nil {
		t.Fatalf("Load() = nil, want non-nil (file exists)")
	}
	if cfg.Enabled() {
		t.Fatalf("cfg.Enabled() = true, want false (env override)")
	}
}
