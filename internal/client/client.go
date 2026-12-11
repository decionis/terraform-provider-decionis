// Package client calls the public Decionis doors the provider uses: the active bundle's rules,
// the bundle key set and the policy worktools. The worktools are reached through Read and Propose
// only. Nothing here can accept, approve, publish or activate a policy: a person does that in
// the Decionis workspace.
package client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	DefaultAPIURL       = "https://api.decionis.com"
	DefaultWorkspaceURL = "https://decionis.com"
	WorktoolsPath       = "/v1/public/policy-worktools/call"
	CurrentRulesPath    = "/v1/edge/policy-bundles/current/rules"
	BundleJWKSPath      = "/.well-known/decionis-policy-bundle-jwks.json"
	maxBodyBytes        = 4 << 20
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

// ActivePolicy is the policy Decionis enforces now: the rules of its active bundle.
type ActivePolicy struct {
	PolicyVersion string
	BundleID      string
	BundleDigest  string
	CoreABI       int64
	RuleIDs       []string
	RulesJSON     string
}

// ActivePolicy reads the rules of the active bundle with the organization API key (policy:read).
// The rules route signs nothing and records no issuance, so reading is not an issuance. An empty
// policyVersion reads the bundle the signed route would issue now; otherwise that exact version,
// which must be active and approved.
func (c *Client) ActivePolicy(ctx context.Context, policyVersion string) (*ActivePolicy, error) {
	if c.apiKey == "" {
		return nil, errors.New("reading the active policy needs api_key (an organization API key with policy:read)")
	}
	path := CurrentRulesPath
	if policyVersion != "" {
		path += "?" + url.Values{"policy_version": {policyVersion}}.Encode()
	}
	raw, err := c.do(ctx, http.MethodGet, path, c.apiKey, nil)
	if err != nil {
		return nil, err
	}
	var body struct {
		PolicyVersion string            `json:"policy_version"`
		BundleID      string            `json:"bundle_id"`
		BundleDigest  string            `json:"bundle_digest"`
		CoreABI       int64             `json:"core_abi"`
		Rules         []json.RawMessage `json:"rules"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || body.BundleID == "" || body.PolicyVersion == "" {
		return nil, &APIError{Status: 502, Code: "POLICY_BUNDLE_RULES_UNREADABLE"}
	}
	ids := make([]string, 0, len(body.Rules))
	for _, rule := range body.Rules {
		var named struct {
			RuleID string `json:"rule_id"`
		}
		if err := json.Unmarshal(rule, &named); err == nil && named.RuleID != "" {
			ids = append(ids, named.RuleID)
		}
	}
	rules := body.Rules
	if rules == nil {
		rules = []json.RawMessage{}
	}
	rulesJSON, _ := json.Marshal(rules)
	return &ActivePolicy{
		PolicyVersion: body.PolicyVersion,
		BundleID:      body.BundleID,
		BundleDigest:  body.BundleDigest,
		CoreABI:       body.CoreABI,
		RuleIDs:       ids,
		RulesJSON:     string(rulesJSON),
	}, nil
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
// (policy:authoring:propose). A retry of the same request (candidate, rationale and base) reuses
// the request id, so Decionis records one proposal.
func (c *Client) Propose(ctx context.Context, target Target, candidate json.RawMessage, rationale string) (*Proposal, error) {
	current, err := c.Read(ctx, target)
	if err != nil {
		return nil, err
	}
	var content any
	if err := json.Unmarshal(candidate, &content); err != nil {
		return nil, fmt.Errorf("the candidate is not JSON: %w", err)
	}
	requestID := RequestID(target, current.RevisionID, content, rationale)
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

// RequestID is one id per proposal request, in UUID form: the policy and its environment, the
// base revision, the candidate and the rationale. Decionis replays a request id only for the same
// request and refuses it with any other (409 POLICY_IDEMPOTENCY_CONFLICT), so every input that
// can change between applies is part of the id. The rationale is trimmed, as Decionis trims it.
func RequestID(target Target, revisionID string, content any, rationale string) string {
	canonical, _ := json.Marshal(content) // map keys are sorted
	contentHash := sha256.Sum256(canonical)
	rationaleHash := sha256.Sum256([]byte(strings.TrimSpace(rationale)))
	sum := sha256.Sum256([]byte(strings.Join([]string{
		target.PolicyID,
		revisionID,
		hex.EncodeToString(contentHash[:]),
		target.Environment,
		hex.EncodeToString(rationaleHash[:]),
	}, "\n")))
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
