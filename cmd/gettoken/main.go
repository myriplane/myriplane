// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/myriplane/pkg/utils/request"
)

// JWT token payload structure
type JWTPayload struct {
	Organizations struct {
		TenantID string `json:"tenantId"`
	} `json:"organizations"`
	Aud []string `json:"aud"`
	Azp string   `json:"azp"`
	Iss string   `json:"iss"`
}

// TokenResponse represents the response from token endpoints
type TokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
}

// decodeBase64URL decodes a base64url encoded string
func decodeBase64URL(input string) ([]byte, error) {
	// Convert URL-safe Base64 to standard Base64
	base64str := strings.ReplaceAll(input, "-", "+")
	base64str = strings.ReplaceAll(base64str, "_", "/")

	// Add padding
	switch len(base64str) % 4 {
	case 2:
		base64str += "=="
	case 3:
		base64str += "="
	}

	// Decode
	return base64.StdEncoding.DecodeString(base64str)
}

// extractTenantIDFromToken extracts tenant ID from JWT token payload
func extractTenantIDFromToken(token string) (string, error) {
	// Split JWT token into parts
	parts := strings.Split(token, ".")
	if len(parts) < 3 {
		return "", fmt.Errorf("invalid JWT token format")
	}

	// Decode the payload (second part)
	payload := parts[1]
	decodedBytes, err := decodeBase64URL(payload)
	if err != nil {
		return "", fmt.Errorf("failed to decode JWT payload: %v", err)
	}

	// Parse JSON
	var jwtPayload JWTPayload
	if err := json.Unmarshal(decodedBytes, &jwtPayload); err != nil {
		return "", fmt.Errorf("failed to parse JWT payload: %v", err)
	}

	return jwtPayload.Organizations.TenantID, nil
}

// makeTokenRequestWithRequestFactory makes an HTTP token request using the utils request factory
func makeTokenRequestWithRequestFactory(ctx context.Context, url, data string, debugLevel int) (*TokenResponse, error) {
	var reqOpts []request.MyriReqOpts
	if debugLevel > 0 {
		reqOpts = append(reqOpts, request.OptionDebuglevel(debugLevel))
	}

	// Create request factory
	factory, err := request.NewReqFactory(reqOpts...)
	if err != nil {
		return nil, fmt.Errorf("failed to create request factory: %v", err)
	}

	// Create a custom HTTP request since we need form data, not JSON
	req, err := http.NewRequestWithContext(ctx, "POST", url, strings.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %v", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	// Create HTTP client using the same transport configuration as the request factory
	transport := &http.Transport{
		TLSClientConfig: factory.MakeTLSCredentials(),
	}

	client := &http.Client{
		Transport: transport,
		Timeout:   factory.Opts.Timeout,
	}

	// Add debug transport if debug level > 1
	if debugLevel > 1 {
		client.Transport = request.CreateDebugTransport(client.Transport, false)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to make request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("request failed with status %d: %s", resp.StatusCode, string(body))
	}

	var tokenResp TokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&tokenResp); err != nil {
		return nil, fmt.Errorf("failed to decode response: %v", err)
	}

	return &tokenResp, nil
}

// testMyriplaneClustersAPI tests the backend token by calling Myriplane API
func testMyriplaneClustersAPI(ctx context.Context, myriURL, endpoint, backendToken string, debugLevel int) error {
	// Construct the API URL
	apiURL := fmt.Sprintf("%s%s", myriURL, endpoint)

	var reqOpts []request.MyriReqOpts
	if debugLevel > 0 {
		reqOpts = append(reqOpts, request.OptionDebuglevel(debugLevel))
	}
	reqOpts = append(reqOpts, request.OptionAuth(backendToken))

	// Create request factory with auth token
	factory, err := request.NewReqFactory(reqOpts...)
	if err != nil {
		return fmt.Errorf("failed to create request factory: %v", err)
	}

	fmt.Println()
	fmt.Println("##### Sequence 11 - Testing Myriplane API #####")
	fmt.Printf("Making POST request to: %s\n", apiURL)
	fmt.Printf("Authorization: Bearer %s...\n", backendToken[:min(20, len(backendToken))])

	if debugLevel > 0 {
		fmt.Printf("Equivalent curl command:\n")
		fmt.Printf("curl -s -X POST -H \"Authorization: Bearer %s\" -H \"Content-Type: application/json\" -d '{\"wide\": true}' '%s'\n", backendToken, apiURL)
	}

	// Create request payload based on the proto definition
	// For ListClustersRequest, we can send an empty request or set wide=true for more details
	requestPayload := map[string]interface{}{
		"wide": true, // Get detailed information including nodes
	}

	if debugLevel > 0 {
		payloadJSON, _ := json.MarshalIndent(requestPayload, "", "  ")
		fmt.Printf("Request payload:\n%s\n", string(payloadJSON))
	}

	resp, err := factory.Send(ctx, "POST", apiURL, requestPayload)
	if err != nil {
		// Check if it's a MyriReqHttpError which might contain response details
		if reqErr, ok := err.(*request.MyriReqHttpError); ok {
			return fmt.Errorf("failed to call Myriplane API: Status %d, Message: %s, Body: %s",
				reqErr.Code, reqErr.Message, reqErr.Body)
		}
		return fmt.Errorf("failed to call Myriplane API: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	// Read response body
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read response body: %v", err)
	}

	fmt.Printf("Response Status: %s\n", resp.Status)
	fmt.Println("Response Body:")

	// Try to format as JSON if possible
	var jsonData interface{}
	if json.Unmarshal(body, &jsonData) == nil {
		formattedJSON, _ := json.MarshalIndent(jsonData, "", "  ")
		fmt.Println(string(formattedJSON))
	} else {
		fmt.Println(string(body))
	}

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		fmt.Println("✅ Myriplane API test successful!")
	} else {
		fmt.Printf("⚠️ Myriplane API returned status %d\n", resp.StatusCode)
	}

	return nil
}

func main() {
	// Parse command line flags
	server := flag.String("server", "", "Keycloak server")
	realm := flag.String("realm", "", "Keycloak realm")
	masterClientID := flag.String("master-client-id", "backend_3-1", "Master client ID")
	masterClientSecret := flag.String("master-client-secret", "", "Master client secret")
	masterUser := flag.String("master-user", "backend_3-1.user", "Master user")
	masterPassword := flag.String("master-password", "Pass#12345", "Master password")
	tenantClientID := flag.String("tenant-client-id", "backend_3-1", "Tenant client ID")
	username := flag.String("username", "user.admin", "Username for password grant")
	debug := flag.Int("debug", 0, "Debug level (0=none, 1=basic, 2=verbose with request/response dumps)")
	test := flag.Bool("test", false, "Test the backend token by calling Myriplane API")
	myriURL := flag.String("myriurl", "https://loginmyriplane", "Myriplane API base URL")
	testEndpoint := flag.String("test-endpoint", "/api/v1/clusters/list", "API endpoint to test (default: /api/v1/clusters/list - POST with JSON body)")
	flag.Parse()

	// Set up context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Show configuration if debug mode is enabled
	if *debug > 0 {
		fmt.Printf("Configuration:\n")
		fmt.Printf("  Server: %s\n", *server)
		fmt.Printf("  Realm: %s\n", *realm)
		fmt.Printf("  Master Client ID: %s\n", *masterClientID)
		fmt.Printf("  Master User: %s\n", *masterUser)
		fmt.Printf("  Tenant Client ID: %s\n", *tenantClientID)
		fmt.Printf("  Username: %s\n", *username)
		fmt.Printf("  Debug Level: %d\n", *debug)
		fmt.Printf("  Test Mode: %t\n", *test)
		if *test {
			fmt.Printf("  Myriplane URL: %s\n", *myriURL)
			fmt.Printf("  Test Endpoint: %s\n", *testEndpoint)
		}
		fmt.Println()
	}

	fmt.Println()
	fmt.Println("##### Sequence 7 #####")
	fmt.Println("##### This operation will be handled by the system integration team. It's not related to Myriplane. #####")

	// Step 1: Get access token using password grant with frontend client
	tokenURL := fmt.Sprintf("https://%s/realms/%s/protocol/openid-connect/token", *server, *realm)
	data := fmt.Sprintf("grant_type=password&client_id=frontend&username=%s&password=%s", *username, *masterPassword)

	fmt.Printf("curl -s -X POST -H \"Content-Type:application/x-www-form-urlencoded\" -d '%s' '%s'\n", data, tokenURL)

	tokenResp, err := makeTokenRequestWithRequestFactory(ctx, tokenURL, data, *debug)
	if err != nil {
		log.Fatalf("Failed to get access token: %v", err)
	}

	fmt.Println("\n## Response ##")
	respJSON, _ := json.MarshalIndent(tokenResp, "", "  ")
	fmt.Println(string(respJSON))

	accessToken := tokenResp.AccessToken
	if accessToken == "" {
		fmt.Println("Access token is empty")
		os.Exit(1)
	}
	fmt.Printf("\n# Access Token: %s\n", accessToken)

	fmt.Println()
	fmt.Println("##### Sequence 9 #####")
	fmt.Println("##### This operation will be handled by the system integration team. It's not related to Myriplane. #####")

	// Step 2: Token exchange
	exchangeData := fmt.Sprintf("grant_type=urn:ietf:params:oauth:grant-type:token-exchange&client_id=frontend&audience=%s&subject_token=%s", *tenantClientID, accessToken)

	fmt.Printf("curl -s -X POST -H \"Content-Type:application/x-www-form-urlencoded\" -d '%s' '%s'\n", exchangeData, tokenURL)

	exchangeResp, err := makeTokenRequestWithRequestFactory(ctx, tokenURL, exchangeData, *debug)
	if err != nil {
		log.Fatalf("Failed to exchange token: %v", err)
	}

	fmt.Println("\n## Response ##")
	exchangeJSON, _ := json.MarshalIndent(exchangeResp, "", "  ")
	fmt.Println(string(exchangeJSON))

	backendToken := exchangeResp.AccessToken
	if backendToken == "" {
		fmt.Println("Backend token is empty")
		os.Exit(1)
	}
	fmt.Printf("\n# Backend Token: %s\n", backendToken)

	// Step 3: Decode backend token
	tenantRealm, err := extractTenantIDFromToken(backendToken)
	if err != nil {
		log.Fatalf("Failed to decode backend token: %v", err)
	}

	// Split token and decode payload for display
	parts := strings.Split(backendToken, ".")
	if len(parts) >= 2 {
		decodedBytes, err := decodeBase64URL(parts[1])
		if err == nil {
			fmt.Printf("\n# Decoded Token: %s\n", backendToken)
			var payload map[string]interface{}
			if json.Unmarshal(decodedBytes, &payload) == nil {
				payloadJSON, _ := json.MarshalIndent(payload, "", "  ")
				fmt.Println(string(payloadJSON))
			}
		}
	}

	fmt.Printf("\n# Tenant Realm: %s\n", tenantRealm)

	// Test Myriplane API if requested
	if *test {
		err := testMyriplaneClustersAPI(ctx, *myriURL, *testEndpoint, backendToken, *debug)
		if err != nil {
			fmt.Printf("❌ Myriplane API test failed: %v\n", err)
		}
	}

	// Show available parameters info
	if !*test {
		fmt.Println()
		fmt.Println("##### Sequence 11 #####")
		fmt.Println("##### The system integration team calls Myriplane API with BACKEND_TOKEN #####")
		fmt.Println("For example:")
		fmt.Printf("curl -s -X PATCH -H \"Authorization: Bearer %s\" -H \"Content-Type: application/json\" -d '{ \"some\": \"api-specific-json\" }' https://myriplane:32222/api/v1/tenant\n", backendToken)
		fmt.Println("** Myriplane should obtain the TENANT_REALM from Bearer using the method mentioned earlier. **")
	}

	fmt.Println()
	if *debug > 0 {
		fmt.Println("✅ Token exchange sequence completed successfully")
		fmt.Printf("   - Access Token: %s...\n", accessToken[:min(20, len(accessToken))])
		fmt.Printf("   - Backend Token: %s...\n", backendToken[:min(20, len(backendToken))])
		fmt.Printf("   - Tenant Realm: %s\n", tenantRealm)
		fmt.Printf("   - Available parameters:\n")
		fmt.Printf("     * Master Client ID: %s\n", *masterClientID)
		fmt.Printf("     * Master Client Secret: %s (configured)\n", (*masterClientSecret)[:10]+"...")
		fmt.Printf("     * Master User: %s\n", *masterUser)
	} else {
		fmt.Println("✅ Token exchange sequence completed successfully")
		fmt.Printf("   - Tenant Realm: %s\n", tenantRealm)
	}
}

// min function for compatibility
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
