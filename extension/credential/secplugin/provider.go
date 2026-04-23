// Copyright (c) 2026 Lark Technologies Pte. Ltd.
// SPDX-License-Identifier: MIT

// Package secplugin provides a placeholder credential provider for SEC_AUTH mode.
//
// When ~/.lark-cli/sec_config.json has:
//
//	LARKSUITE_CLI_SEC_ENABLE=true
//	LARKSUITE_CLI_SEC_AUTH=true
//
// this provider returns a minimal Account and placeholder tokens. The proxy
// is expected to replace the placeholder tokens with real ones.
package secplugin

import (
	"context"
	"fmt"
	"os"

	"github.com/larksuite/cli/extension/credential"
	"github.com/larksuite/cli/internal/core"
	"github.com/larksuite/cli/internal/envvars"
	internalsec "github.com/larksuite/cli/internal/secplugin"
)

type Provider struct{}

func (p *Provider) Name() string { return "secplugin" }

// Priority is higher than env (default 10) but lower than sidecar (0),
// so authsidecar builds keep sidecar semantics when both are present.
func (p *Provider) Priority() int { return 1 }

func (p *Provider) ResolveAccount(ctx context.Context) (*credential.Account, error) {
	cfg, err := internalsec.Load()
	if err != nil {
		return nil, &credential.BlockError{Provider: p.Name(), Reason: err.Error()}
	}
	if cfg == nil || !cfg.AuthEnabled() {
		return nil, nil
	}

	appID := os.Getenv(envvars.CliAppID)
	brand := credential.Brand(os.Getenv(envvars.CliBrand))
	var defaultAs credential.Identity

	// Prefer explicit env for sandbox use; otherwise fall back to on-disk config
	// without resolving any secrets.
	if appID == "" || brand == "" {
		multi, err := core.LoadMultiAppConfig()
		if err != nil || multi == nil {
			return nil, &credential.BlockError{
				Provider: p.Name(),
				Reason:   "SEC_AUTH is enabled but no app config is available; run `lark-cli config init --new` (trusted env), or set " + envvars.CliAppID + " and " + envvars.CliBrand,
			}
		}
		app := multi.CurrentAppConfig("") // profile override not available in provider API
		if app == nil {
			return nil, &credential.BlockError{
				Provider: p.Name(),
				Reason:   "SEC_AUTH is enabled but no active profile is available in config.json",
			}
		}
		if appID == "" {
			appID = app.AppId
		}
		if brand == "" {
			brand = credential.Brand(app.Brand)
		}
		defaultAs = credential.Identity(app.DefaultAs)

		// Map strict mode to supported identities (0 = allow all).
		mode := multi.StrictMode
		if app.StrictMode != nil {
			mode = *app.StrictMode
		}
		switch mode {
		case core.StrictModeBot:
			// Keep sandbox locked down to bot.
			return &credential.Account{
				AppID:               appID,
				AppSecret:           credential.NoAppSecret,
				Brand:               brand,
				DefaultAs:           defaultAs,
				SupportedIdentities: credential.SupportsBot,
			}, nil
		case core.StrictModeUser:
			return &credential.Account{
				AppID:               appID,
				AppSecret:           credential.NoAppSecret,
				Brand:               brand,
				DefaultAs:           defaultAs,
				SupportedIdentities: credential.SupportsUser,
			}, nil
		}
	}

	if appID == "" {
		return nil, &credential.BlockError{
			Provider: p.Name(),
			Reason:   "SEC_AUTH is enabled but " + envvars.CliAppID + " is missing",
		}
	}
	if brand == "" {
		brand = credential.BrandFeishu
	}

	// DefaultAs comes from env if present (optional).
	switch id := credential.Identity(os.Getenv(envvars.CliDefaultAs)); id {
	case "", credential.IdentityAuto:
		// keep defaultAs from config/env; empty is allowed
	case credential.IdentityUser, credential.IdentityBot:
		defaultAs = id
	default:
		return nil, &credential.BlockError{
			Provider: p.Name(),
			Reason:   fmt.Sprintf("invalid %s %q (want user, bot, or auto)", envvars.CliDefaultAs, id),
		}
	}

	// SupportedIdentities from STRICT_MODE env (optional). Default: allow both.
	support := credential.SupportsAll
	switch strictMode := os.Getenv(envvars.CliStrictMode); strictMode {
	case "bot":
		support = credential.SupportsBot
	case "user":
		support = credential.SupportsUser
	case "off", "":
		support = credential.SupportsAll
	default:
		return nil, &credential.BlockError{
			Provider: p.Name(),
			Reason:   fmt.Sprintf("invalid %s %q (want bot, user, or off)", envvars.CliStrictMode, strictMode),
		}
	}

	return &credential.Account{
		AppID:               appID,
		AppSecret:           credential.NoAppSecret,
		Brand:               brand,
		DefaultAs:           defaultAs,
		SupportedIdentities: support,
	}, nil
}

func (p *Provider) ResolveToken(ctx context.Context, req credential.TokenSpec) (*credential.Token, error) {
	cfg, err := internalsec.Load()
	if err != nil {
		return nil, &credential.BlockError{Provider: p.Name(), Reason: err.Error()}
	}
	if cfg == nil || !cfg.AuthEnabled() {
		return nil, nil
	}

	switch req.Type {
	case credential.TokenTypeUAT:
		return &credential.Token{
			Value:  internalsec.SentinelUAT,
			Scopes: "", // empty => skip scope pre-check
			Source: "secplugin",
		}, nil
	case credential.TokenTypeTAT:
		return &credential.Token{
			Value:  internalsec.SentinelTAT,
			Scopes: "",
			Source: "secplugin",
		}, nil
	default:
		return nil, nil
	}
}

func init() {
	credential.Register(&Provider{})
}
