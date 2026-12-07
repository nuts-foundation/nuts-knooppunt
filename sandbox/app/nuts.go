package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/nuts-foundation/nuts-knooppunt/test/testdata/vectors/plataan"
)

// nutsConfig is what this process needs to talk to its own node: where to reach
// it, which subject's wallet to act from, and what to ask for. The authorization
// servers it asks are not here; those come from the directory.
type nutsConfig struct {
	InternalBaseURL string
	Subject         string
	Scope           string
	FacilityType    string
}

func nutsConfigFromEnv() nutsConfig {
	return nutsConfig{
		// Same variable the reset wiring reads (NewConfigFromEnv). Both address
		// the knooppunt's internal mux on :8081, which proxies the node under
		// /nuts, so two names for it was one too many. KNOOPPUNT_INTERNAL_URL is
		// the survivor because NUTS_ is the node's own configuration prefix
		// (NUTS_POLICY_DIRECTORY and friends), and a sandbox setting wearing it
		// reads as node config that the node never sees.
		InternalBaseURL: envOr("KNOOPPUNT_INTERNAL_URL", "http://localhost:8081"),
		// The seed pipeline (test/testdata/cmd/main.go) creates De Plataan's
		// Nuts subject under its URA, not a human-readable name - matching
		// the PEP in front of it, whose own authorization config is keyed
		// by URA (DATA_HOLDER_ORGANIZATION_URA). A literal name here used
		// to be docker-compose's own default (bootstrap-nuts.sh); both now
		// default to the URA so neither environment needs an override.
		Subject:      envOr("SANDBOX_NUTS_SUBJECT", plataan.URA),
		Scope:        envOr("SANDBOX_BGZ_SCOPE", "bgz"),
		FacilityType: envOr("SANDBOX_FACILITY_TYPE", "Z3"),
	}
}

// organizationContextCredential carries the one claim nothing else on this
// path supplies. The UZI certificate's SAN holds the URA and the practitioner
// context holds the practitioner, but neither knows a facility type.
//
// It deliberately sets no issuer and no credentialSubject.id: the token
// endpoint rejects a request credential carrying either, and the node's client
// fills both in from the requester's DID before the credential is verified.
//
// This is a caller assertion. It demonstrates the plumbing, not organizational
// assurance, and nothing ties its facility type to the URA the X509 credential
// carries.
func organizationContextCredential(cfg nutsConfig) map[string]any {
	return map[string]any{
		"@context":          []string{"https://www.w3.org/2018/credentials/v1"},
		"type":              []string{"VerifiableCredential", "SandboxOrganizationContextCredential"},
		"credentialSubject": map[string]any{"facilityType": cfg.FacilityType},
	}
}

// employeeCredential states who is acting, as a NutsEmployeeCredential in the
// shape the Nuts node itself issues for a user session (nuts-node
// auth/api/iam/user.go): identifier, name and roleName, filled from the
// practitioner's Dezi sign-in. roleName carries the role code rather than the
// role's name, because the PDP passes user_role to Mitz as a code
// (component/pdp/mitz.go). Like the organization context, it sets no issuer and
// no credentialSubject.id, for the same reason.
//
// This is a caller assertion too: the requesting organization vouches for its
// practitioner, and nothing checks the claim against Dezi: the sandbox does not
// hand the node the attestation.
func employeeCredential(session authSession) map[string]any {
	return map[string]any{
		"@context": []string{"https://www.w3.org/2018/credentials/v1", "https://nuts.nl/credentials/v1"},
		"type":     []string{"VerifiableCredential", "NutsEmployeeCredential"},
		"credentialSubject": map[string]any{
			"identifier": session.DeziNumber,
			"name":       session.fullName(),
			"roleName":   session.RoleCode,
		},
	}
}

type nutsClient struct {
	cfg  nutsConfig
	http *http.Client
}

func newNutsClient(cfg nutsConfig) *nutsClient {
	return &nutsClient{cfg: cfg, http: &http.Client{Transport: newCaptureTransport("authorization", nil), Timeout: 15 * time.Second}}
}

// requestToken exchanges the practitioner's session for a service access token
// at the given authorization server. The practitioner goes in as a request
// credential next to the organization context, and the node presents both
// alongside the X509 credential from its wallet.
//
// The server is an address the directory published. The wallet the request is
// made from is a separate choice, the subject in the path below, which is what
// lets this installation ask a holder's own authorization server, including the
// one published for itself.
func (c *nutsClient) requestToken(ctx context.Context, session authSession, authorizationServer string) (string, error) {
	body, err := json.Marshal(map[string]any{
		"authorization_server": authorizationServer,
		"scope":                c.cfg.Scope,
		// Bearer is explicit: the node defaults to DPoP, which would need a
		// possession proof bound to method, URL and token.
		"token_type": "Bearer",
		"credentials": []map[string]any{
			organizationContextCredential(c.cfg),
			employeeCredential(session),
		},
	})
	if err != nil {
		return "", fmt.Errorf("request service access token: %w", err)
	}

	url := c.cfg.InternalBaseURL + "/nuts/internal/auth/v2/" + c.cfg.Subject + "/request-service-access-token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("request service access token: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	res, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("request service access token: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return "", fmt.Errorf("request service access token: status %d: %s", res.StatusCode, detail)
	}

	responseBody, err := io.ReadAll(res.Body)
	if err != nil {
		return "", fmt.Errorf("request service access token: read response: %w", err)
	}
	var token struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(responseBody, &token); err != nil {
		return "", fmt.Errorf("request service access token: decode response: %w", err)
	}
	if token.AccessToken == "" {
		return "", fmt.Errorf("request service access token: response carried no access_token")
	}
	return token.AccessToken, nil
}

// introspect resolves the token into the claims a PEP would put in the PDP's
// input.subject. The token response itself carries only the opaque token, so
// this is the only way to see what the authorization flow will consume.
func (c *nutsClient) introspect(ctx context.Context, token string) (map[string]any, error) {
	form := url.Values{"token": {token}}
	endpoint := c.cfg.InternalBaseURL + "/nuts/internal/auth/v2/accesstoken/introspect"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("introspect access token: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	res, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("introspect access token: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("introspect access token: status %d", res.StatusCode)
	}

	var claims map[string]any
	if err := json.NewDecoder(res.Body).Decode(&claims); err != nil {
		return nil, fmt.Errorf("introspect access token: decode response: %w", err)
	}
	return claims, nil
}
