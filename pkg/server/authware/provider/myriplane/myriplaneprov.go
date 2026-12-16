// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package myriplaneprovider

import (
	"context"
	"fmt"
	"strings"

	"github.com/myriplane/cmd/myriplane/tokens"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	authspec "github.com/myriplane/pkg/apispec/v1/auth"
	baseprovider "github.com/myriplane/pkg/server/authware/provider/base"
	"github.com/myriplane/pkg/utils"
)

// MyriplaneProvider implements local password authentication for internal users
type MyriplaneProvider struct {
	baseprovider.BaseProvider
	jwtFac *tokens.JWTFactory
}

func NewMyriplaneProvider(cfg *baseprovider.AuthProviderConfig) (*MyriplaneProvider, error) {
	if cfg == nil {
		return nil, fmt.Errorf("nil provider config")
	}
	if strings.TrimSpace(cfg.Name) == "" {
		cfg.Name = "myriplane"
	}
	return &MyriplaneProvider{
		BaseProvider: baseprovider.BaseProvider{Config: cfg},
	}, nil
}

func (p *MyriplaneProvider) Initialize(ctx context.Context) error {
	v := ctx.Value(baseprovider.CtxKeyJWTFactory)
	if fac, ok := v.(*tokens.JWTFactory); ok && fac != nil {
		p.jwtFac = fac
		return nil
	}
	return fmt.Errorf("jwt factory not provided")
}

func (p *MyriplaneProvider) Shutdown(ctx context.Context) error { return nil }
func (p *MyriplaneProvider) IsHealthy(ctx context.Context) bool { return true }

// LoginWithSecret authenticates against stored internal users (provider "myriplane")
func (p *MyriplaneProvider) LoginWithSecret(ctx context.Context, req *authspec.LoginWithSecretRequest) (resp *authspec.LoginWithSecretResponse, err error) {
	if req == nil || strings.TrimSpace(req.Identity) == "" || strings.TrimSpace(req.Secret) == "" {
		return nil, fmt.Errorf("missing credentials")
	}

	user, err := apiobjects.FindUserByIdentity(req.Identity, "myriplane")
	if err != nil || user == nil || user.Hash == nil {
		return nil, fmt.Errorf("invalid credentials")
	}

	match, err := utils.Argon2CompareHashAndSecret(req.Secret, *user.Hash)
	if err != nil {
		return nil, fmt.Errorf("error comparing secret: %v", err)
	}
	if !match {
		// also accept sha256(password) pre-hash compatibility
		networkHash := utils.GenerateMyriplaneNetworkPassHash(req.Secret)
		match, err = utils.Argon2CompareHashAndSecret(networkHash, *user.Hash)
		if err != nil {
			return nil, fmt.Errorf("error comparing secret: %v", err)
		}
		if !match {
			return nil, fmt.Errorf("invalid credentials")
		}
	}

	token, _, err := p.jwtFac.CreateToken(user)
	if err != nil {
		return nil, fmt.Errorf("error creating token: %v", err)
	}
	resp = &authspec.LoginWithSecretResponse{
		Provider:     p.Name(),
		Providertype: p.Type(),
		Username:     user.Username,
		Email:        user.Email,
		Token:        token,
	}
	return resp, nil
}

// LoginOIDC is not supported for local provider
func (p *MyriplaneProvider) LoginOIDC(ctx context.Context, req *authspec.LoginOIDCRequest) (resp *authspec.LoginOIDCResponse, err error) {
	return nil, fmt.Errorf("not implemented")
}

// ValidateToken: tokens for this provider are JWTs issued by the core JWTFactory and validated upstream
func (p *MyriplaneProvider) ValidateToken(token string) (user *apiobjects.User, valid bool, err error) {
	return nil, false, nil
}
