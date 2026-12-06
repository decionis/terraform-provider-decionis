// Package client calls the two public Decionis doors the provider uses: the signed policy bundle
// (with its JWKS) and the policy worktools. The worktools are reached through Read and Propose
// only. Nothing here can accept, approve, publish or activate a policy: a person does that in
// the Decionis workspace.
package client

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	DefaultAPIURL       = "https://api.decionis.com"
	DefaultWorkspaceURL = "https://decionis.com"
	WorktoolsPath       = "/v1/public/policy-worktools/call"
	CurrentBundlePath   = "/v1/edge/policy-bundles/current"
	BundleJWKSPath      = "/.well-known/decionis-policy-bundle-jwks.json"
	// The newest edge module ABI: the issuer signs the oldest format the rules need.
	bundleABI    = 12
	maxBodyBytes = 4 << 20
)

// APIError is a non-2xx answer from Decionis.
type APIError struct {
	Status int
	Code   string
}

func (e *APIError) Error() string { return fmt.Sprintf("Decionis answered %d %s", e.Status, e.Code) }

// Client holds the origin and the credentials the provider was configured with.
type Client struct {
	origin      string
	apiKey      string
	policyToken string
	userAgent   string
	http        *http.Client
}

func New(origin, apiKey, policyToken, version string) *Client {
	origin = strings.TrimRight(origin, "/")
	origin = strings.TrimSuffix(origin, "/v1")
	return &Client{
		origin:      origin,
		apiKey:      apiKey,
		policyToken: policyToken,
		userAgent:   "terraform-provider-decionis/" + version,
		http:        &http.Client{Timeout: 30 * time.Second},
	}
}

// JWK is one public key of the bundle key set.
type JWK struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Kid string `json:"kid"`
}

// JWKS is the bundle key set, with the document as served.
type JWKS struct {
	Keys []JWK           `json:"keys"`
	Raw  json.RawMessage `json:"-"`
}

// JWKS reads the published policy bundle key set. It needs no credentials.
func (c *Client) JWKS(ctx context.Context) (*JWKS, error) {
	raw, err := c.do(ctx, http.MethodGet, BundleJWKSPath, "", nil)
	if err != nil {
		return nil, err
	}
	var set JWKS
	if err := json.Unmarshal(raw, &set); err != nil {
		return nil, &APIError{Status: 502, Code: "POLICY_BUNDLE_JWKS_UNREADABLE"}
	}
	set.Raw = raw
	return &set, nil
}

// ActiveBundle is the policy Decionis enforces now, from its verified signed bundle.
type ActiveBundle struct {
	PolicyVersion string
	BundleID      string
	CoreABI       int64
	RuleIDs       []string
	RulesJSON     string
}

// ActiveBundle reads the current signed bundle with the organization API key (policy:read) and
// checks its signature against the published key set. Decionis records the read as an issuance.
func (c *Client) ActiveBundle(ctx context.Context) (*ActiveBundle, error) {
	if c.apiKey == "" {
		return nil, errors.New("reading the active policy needs api_key (an organization API key with policy:read)")
	}
	raw, err := c.do(ctx, http.MethodGet, fmt.Sprintf("%s?abi=%d", CurrentBundlePath, bundleABI), c.apiKey, nil)
	if err != nil {
		return nil, err
	}
	var issued struct {
		SignedBundle string `json:"signed_bundle"`
	}
	if err := json.Unmarshal(raw, &issued); err != nil || issued.SignedBundle == "" {
		return nil, &APIError{Status: 502, Code: "POLICY_BUNDLE_UNREADABLE"}
	}
	set, err := c.JWKS(ctx)
	if err != nil {
		return nil, err
	}
	claims, err := VerifiedClaims(issued.SignedBundle, set)
	if err != nil {
		return nil, err
	}
	var body struct {
		PolicyVersion string `json:"policy_version"`
		BundleID      string `json:"bundle_id"`
		CoreABI       int64  `json:"core_abi"`
		Bundle        struct {
			BundleID string            `json:"bundle_id"`
			Rules    []json.RawMessage `json:"rules"`
		} `json:"bundle"`
	}
	if err := json.Unmarshal(claims, &body); err != nil {
		return nil, &APIError{Status: 502, Code: "POLICY_BUNDLE_UNREADABLE"}
	}
	ids := make([]string, 0, len(body.Bundle.Rules))
	for _, rule := range body.Bundle.Rules {
		var named struct {
			RuleID string `json:"rule_id"`
		}
		if err := json.Unmarshal(rule, &named); err == nil && named.RuleID != "" {
			ids = append(ids, named.RuleID)
		}
	}
	rules := body.Bundle.Rules
	if rules == nil {
		rules = []json.RawMessage{}
	}
	rulesJSON, _ := json.Marshal(rules)
	bundleID := body.Bundle.BundleID
	if bundleID == "" {
		bundleID = body.BundleID
	}
	return &ActiveBundle{
		PolicyVersion: body.PolicyVersion,
		BundleID:      bundleID,
		CoreABI:       body.CoreABI,
		RuleIDs:       ids,
		RulesJSON:     string(rulesJSON),
	}, nil
}

// VerifiedClaims answers the claims of an EdDSA compact JWS that a key in set verifies.
func VerifiedClaims(token string, set *JWKS) (json.RawMessage, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, &APIError{Status: 502, Code: "POLICY_BUNDLE_MALFORMED"}
	}
	headerBytes, err1 := base64.RawURLEncoding.DecodeString(parts[0])
	payload, err2 := base64.RawURLEncoding.DecodeString(parts[1])
	signature, err3 := base64.RawURLEncoding.DecodeString(parts[2])
	if err1 != nil || err2 != nil || err3 != nil {
		return nil, &APIError{Status: 502, Code: "POLICY_BUNDLE_MALFORMED"}
	}
	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(headerBytes, &header); err != nil || header.Alg != "EdDSA" {
		return nil, &APIError{Status: 502, Code: "POLICY_BUNDLE_MALFORMED"}
	}
	for _, key := range set.Keys {
		if key.Kid != header.Kid || key.Kty != "OKP" || key.Crv != "Ed25519" {
			continue
		}
		public, err := base64.RawURLEncoding.DecodeString(key.X)
		if err != nil || len(public) != ed25519.PublicKeySize {
			break
		}
		if !ed25519.Verify(public, []byte(parts[0]+"."+parts[1]), signature) {
			return nil, &APIError{Status: 502, Code: "POLICY_BUNDLE_SIGNATURE_INVALID"}
		}
		return payload, nil
	}
	return nil, &APIError{Status: 502, Code: "POLICY_BUNDLE_KEY_UNKNOWN"}
}

// Target names one workspace policy.
type Target struct {
	Environment string
	PolicyID    string
}

// Revision is a policy's current revision, as the worktools read it.
type Revision struct {
	RevisionID    string
	Sequence      int64
	WorkspacePath string
	Content       json.RawMessage
}

// Read reads the policy's current revision (policy:authoring:read).
func (c *Client) Read(ctx context.Context, target Target) (*Revision, error) {
	data, err := c.worktool(ctx, operationRead, map[string]any{
		"environment": target.Environment,
		"purpose":     "policy-authoring",
		"policyId":    target.PolicyID,
	})
	if err != nil {
		return nil, err
	}
	var read struct {
		Context struct {
			RevisionID    string `json:"revisionId"`
			Sequence      int64  `json:"sequence"`
			WorkspacePath string `json:"workspacePath"`
		} `json:"context"`
		Content json.RawMessage `json:"content"`
	}
	if err := json.Unmarshal(data, &read); err != nil || read.Context.RevisionID == "" || read.Context.Sequence < 1 {
		return nil, errors.New("Decionis answered the policy read without a revision")
	}
	return &Revision{
		RevisionID:    read.Context.RevisionID,
		Sequence:      read.Context.Sequence,
		WorkspacePath: read.Context.WorkspacePath,
		Content:       read.Content,
	}, nil
}

// Proposal is an open proposal. It changes nothing until a person accepts it.
type Proposal struct {
	ID              string
	Status          string
	RevisionID      string
	RequestID       string
	CandidateDigest string
	WorkspacePath   string
}

// Propose submits candidate (a PolicyContent document) against the policy's current revision
// (policy:authoring:propose). A retry with the same candidate and base reuses the request id,
// so Decionis records one proposal.
func (c *Client) Propose(ctx context.Context, target Target, candidate json.RawMessage, rationale string) (*Proposal, error) {
	current, err := c.Read(ctx, target)
	if err != nil {
		return nil, err
	}
	var content any
	if err := json.Unmarshal(candidate, &content); err != nil {
		return nil, fmt.Errorf("the candidate is not JSON: %w", err)
	}
	requestID := RequestID(target.PolicyID, current.RevisionID, content)
	data, err := c.worktool(ctx, operationPropose, map[string]any{
		"environment":      target.Environment,
		"purpose":          "policy-authoring",
		"policyId":         target.PolicyID,
		"revisionId":       current.RevisionID,
		"expectedSequence": current.Sequence,
		"requestId":        requestID,
		"candidate":        content,
		"rationale":        rationale,
	})
	if err != nil {
		return nil, err
	}
	var proposed struct {
		Status  string `json:"status"`
		Context struct {
			WorkspacePath string `json:"workspacePath"`
		} `json:"context"`
		Proposal struct {
			ID              string `json:"id"`
			CandidateDigest string `json:"candidateDigest"`
		} `json:"proposal"`
	}
	if err := json.Unmarshal(data, &proposed); err != nil || proposed.Proposal.ID == "" {
		return nil, errors.New("Decionis answered the proposal without an id")
	}
	path := proposed.Context.WorkspacePath
	if path == "" {
		path = current.WorkspacePath
	}
	status := proposed.Status
	if status == "" {
		status = "PROPOSED"
	}
	return &Proposal{
		ID:              proposed.Proposal.ID,
		Status:          status,
		RevisionID:      current.RevisionID,
		RequestID:       requestID,
		CandidateDigest: proposed.Proposal.CandidateDigest,
		WorkspacePath:   path,
	}, nil
}

// RequestID is one id per (policy, base revision, candidate), in UUID form.
func RequestID(policyID, revisionID string, content any) string {
	canonical, _ := json.Marshal(content) // map keys are sorted
	contentHash := sha256.Sum256(canonical)
	sum := sha256.Sum256([]byte(policyID + "\n" + revisionID + "\n" + hex.EncodeToString(contentHash[:])))
	h := hex.EncodeToString(sum[:])
	variant := "89ab"[int(sum[8]>>4)&0x3]
	return fmt.Sprintf("%s-%s-5%s-%c%s-%s", h[0:8], h[8:12], h[13:16], variant, h[17:20], h[20:32])
}

// The only worktool operations this client sends.
type worktoolOperation string

const (
	operationRead    worktoolOperation = "read"
	operationPropose worktoolOperation = "propose"
)

func (c *Client) worktool(ctx context.Context, operation worktoolOperation, input map[string]any) (json.RawMessage, error) {
	if c.policyToken == "" {
		return nil, errors.New("reading and proposing a policy need policy_token (a delegated policy token with policy:authoring:read and policy:authoring:propose)")
	}
	body, err := json.Marshal(map[string]any{"operation": operation, "input": input})
	if err != nil {
		return nil, err
	}
	raw, err := c.do(ctx, http.MethodPost, WorktoolsPath, c.policyToken, body)
	if err != nil {
		return nil, err
	}
	var answer struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &answer); err != nil || len(answer.Data) == 0 || answer.Data[0] != '{' {
		return nil, &APIError{Status: 502, Code: "POLICY_WORKTOOL_UNREADABLE"}
	}
	return answer.Data, nil
}

func (c *Client) do(ctx context.Context, method, path, bearer string, body []byte) (json.RawMessage, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.origin+path, reader)
	if err != nil {
		return nil, err
	}
	request.Header.Set("accept", "application/json")
	request.Header.Set("user-agent", c.userAgent)
	if body != nil {
		request.Header.Set("content-type", "application/json")
	}
	if bearer != "" {
		request.Header.Set("authorization", "Bearer "+bearer)
	}
	response, err := c.http.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxBodyBytes {
		return nil, &APIError{Status: 502, Code: "RESPONSE_TOO_LARGE"}
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		var failure struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &failure)
		if failure.Error == "" {
			failure.Error = "REQUEST_FAILED"
		}
		return nil, &APIError{Status: response.StatusCode, Code: failure.Error}
	}
	return raw, nil
}
