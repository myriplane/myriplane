// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package session

import (
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
)

type Claims struct {
	jwt.RegisteredClaims
	Roles        []string `json:"roles"`
	Permissions  []string `json:"permissions"`
	SessionID    string   `json:"session_id"`
	IPAddress    string   `json:"ip_address"`
	TenantID     string   `json:"tenant_id"`
	TokenVersion int64    `json:"token_version"`
}

func GenerateNewTokenForRoot(rootuser *apiobjects.RootUser, key string, session string, ip string) (token string, tokenid string, err error) {

	tokenid = uuid.New().String()

	wrap := apiobjects.SerWrapRootUser(rootuser)
	wrap.UpdateLastTokenVersion()
	claims := Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:  "myriplane",
			Subject: "root",
			//			Audience:  jwt.ClaimStrings{"your-app"},
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour * 24)),
			NotBefore: jwt.NewNumericDate(time.Now()),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ID:        tokenid,
		},
		//		Roles:        user.Roles,
		//		Permissions:  user.Permissions,
		SessionID: session,
		IPAddress: ip,
		//		TenantID:     "tenant123",
		TokenVersion: wrap.GetLastGoodTokenVersion(),
	}

	tok := jwt.NewWithClaims(jwt.SigningMethodHS512, claims)
	token, err = tok.SignedString([]byte(key))
	return
}
