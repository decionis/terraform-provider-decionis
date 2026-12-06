// Package fakedecionis is a loopback stand-in for the Decionis doors the provider calls, for
// tests. It records every request and answers 404 to anything else.
package fakedecionis

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
)

const (
	RevisionID = "7c9e6679-7425-40de-944b-e07fc1f90ae7"
	ProposalID = "0f8fad5b-d9cb-469f-a165-70867728950e"
	Kid        = "fake-1"
)

// Request is one request the fake received.
type Request struct {
	Method        string
	Path          string
	Authorization string
	Operation     string
	Input         map[string]any
}

// Server is the fake. Rules are the active bundle's rules.
type Server struct {
	*httptest.Server
	Rules    []map[string]any
	mu       sync.Mutex
	requests []Request
	private  ed25519.PrivateKey
	public   ed25519.PublicKey
}

func New() *Server {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	s := &Server{public: public, private: private, Rules: []map[string]any{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.handle))
	return s
}

// Requests answers what the fake has received so far.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

// SignedBundle is the current bundle, signed with the fake's key.
func (s *Server) SignedBundle() string {
	encode := func(value any) string {
		raw, _ := json.Marshal(value)
		return base64.RawURLEncoding.EncodeToString(raw)
	}
	header := encode(map[string]any{"alg": "EdDSA", "typ": "decionis-policy-bundle+jwt", "kid": Kid})
	claims := encode(map[string]any{
		"policy_version": "payments-2026.12",
		"bundle_id":      "b1",
		"core_abi":       3,
		"bundle":         map[string]any{"bundle_id": "b1", "version": "payments-2026.12", "rules": s.Rules},
	})
	signature := ed25519.Sign(s.private, []byte(header+"."+claims))
	return header + "." + claims + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	recorded := Request{Method: r.Method, Path: r.URL.RequestURI(), Authorization: r.Header.Get("authorization")}
	var call struct {
		Operation string         `json:"operation"`
		Input     map[string]any `json:"input"`
	}
	if len(body) > 0 {
		_ = json.Unmarshal(body, &call)
		recorded.Operation, recorded.Input = call.Operation, call.Input
	}
	s.mu.Lock()
	s.requests = append(s.requests, recorded)
	s.mu.Unlock()

	answer := func(status int, value any) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(value)
	}
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/v1/edge/policy-bundles/current":
		if r.Header.Get("authorization") == "" {
			answer(401, map[string]any{"error": "UNAUTHORIZED"})
			return
		}
		answer(200, map[string]any{"signed_bundle": s.SignedBundle()})
	case r.Method == http.MethodGet && r.URL.Path == "/.well-known/decionis-policy-bundle-jwks.json":
		answer(200, map[string]any{"keys": []map[string]any{{
			"kty": "OKP", "crv": "Ed25519", "kid": Kid, "x": base64.RawURLEncoding.EncodeToString(s.public),
		}}})
	case r.Method == http.MethodPost && r.URL.Path == "/v1/public/policy-worktools/call":
		context := map[string]any{
			"policyId":      call.Input["policyId"],
			"revisionId":    RevisionID,
			"sequence":      4,
			"workspacePath": "/workspace?view=policies&policy=p",
		}
		switch call.Operation {
		case "read":
			answer(200, map[string]any{"data": map[string]any{"context": context, "content": map[string]any{"encoded": nil}}})
		case "propose":
			answer(200, map[string]any{"data": map[string]any{
				"context":  context,
				"proposal": map[string]any{"id": ProposalID, "candidateDigest": "sha256:ab"},
				"status":   "PROPOSED",
			}})
		default:
			answer(404, map[string]any{"error": "NOT_FOUND"})
		}
	default:
		answer(404, map[string]any{"error": "NOT_FOUND"})
	}
}
