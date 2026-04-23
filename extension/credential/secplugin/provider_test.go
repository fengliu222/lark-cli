// Copyright (c) 2026 Lark Technologies Pte. Ltd.
// SPDX-License-Identifier: MIT

package secplugin

import (
	"context"
	"testing"

	"github.com/larksuite/cli/internal/envvars"
	internalsec "github.com/larksuite/cli/internal/secplugin"
)

func TestProvider_UsesSecConfigDefaults(t *testing.T) {
	prev := loadSecConfig
	t.Cleanup(func() { loadSecConfig = prev })

	loadSecConfig = func() (*internalsec.Config, error) {
		return &internalsec.Config{
			Enable:     true,
			Auth:       true,
			AppID:      "cli_test_app",
			Brand:      "lark",
			DefaultAs:  "bot",
			StrictMode: "bot",
		}, nil
	}

	t.Setenv(envvars.CliAppID, "")
	t.Setenv(envvars.CliBrand, "")
	t.Setenv(envvars.CliDefaultAs, "")
	t.Setenv(envvars.CliStrictMode, "")

	p := &Provider{}
	acct, err := p.ResolveAccount(context.Background())
	if err != nil {
		t.Fatalf("ResolveAccount() error = %v", err)
	}
	if acct == nil {
		t.Fatal("ResolveAccount() = nil, want account")
	}
	if acct.AppID != "cli_test_app" {
		t.Fatalf("acct.AppID = %q, want %q", acct.AppID, "cli_test_app")
	}
	if string(acct.Brand) != "lark" {
		t.Fatalf("acct.Brand = %q, want %q", acct.Brand, "lark")
	}
	if string(acct.DefaultAs) != "bot" {
		t.Fatalf("acct.DefaultAs = %q, want %q", acct.DefaultAs, "bot")
	}
	// StrictMode=bot => SupportsBot only.
	if acct.SupportedIdentities != 2 {
		t.Fatalf("acct.SupportedIdentities = %d, want %d (SupportsBot)", acct.SupportedIdentities, 2)
	}
}

func TestProvider_EnvOverridesSecConfigDefaults(t *testing.T) {
	prev := loadSecConfig
	t.Cleanup(func() { loadSecConfig = prev })

	loadSecConfig = func() (*internalsec.Config, error) {
		return &internalsec.Config{
			Enable:     true,
			Auth:       true,
			AppID:      "cli_test_app",
			Brand:      "feishu",
			DefaultAs:  "bot",
			StrictMode: "bot",
		}, nil
	}

	t.Setenv(envvars.CliAppID, "cli_env_app")
	t.Setenv(envvars.CliBrand, "lark")
	t.Setenv(envvars.CliDefaultAs, "user")
	t.Setenv(envvars.CliStrictMode, "user")

	p := &Provider{}
	acct, err := p.ResolveAccount(context.Background())
	if err != nil {
		t.Fatalf("ResolveAccount() error = %v", err)
	}
	if acct == nil {
		t.Fatal("ResolveAccount() = nil, want account")
	}
	if acct.AppID != "cli_env_app" {
		t.Fatalf("acct.AppID = %q, want %q", acct.AppID, "cli_env_app")
	}
	if string(acct.Brand) != "lark" {
		t.Fatalf("acct.Brand = %q, want %q", acct.Brand, "lark")
	}
	if string(acct.DefaultAs) != "user" {
		t.Fatalf("acct.DefaultAs = %q, want %q", acct.DefaultAs, "user")
	}
	// StrictMode=user => SupportsUser only (bit 1).
	if acct.SupportedIdentities != 1 {
		t.Fatalf("acct.SupportedIdentities = %d, want %d (SupportsUser)", acct.SupportedIdentities, 1)
	}
}
