// Package fakedecionis is a loopback stand-in for the Decionis doors the provider calls, for
// tests. It records every request and answers 404 to anything else. Like Decionis, it replays a
// propose request id only for the same request and refuses it with any other.
package fakedecionis

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
)

const (
	PolicyVersion = "payments-2026.12"
	RevisionID    = "7c9e6679-7425-40de-944b-e07fc1f90ae7"
	ProposalID    = "0f8fad5b-d9cb-469f-a165-70867728950e"
	Kid           = "fake-1"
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
	public   ed25519.PublicKey
	// proposals holds each propose request id's request and answer, for replays.
	proposals map[string]proposed
}

type proposed struct {
	request string
	answer  map[string]any
}

func New() *Server {
	public, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	s := &Server{public: public, Rules: []map[string]any{}, proposals: map[string]proposed{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.handle))
	return s
}

// Requests answers what the fake has received so far.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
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
	case r.Method == http.MethodGet && r.URL.Path == "/v1/edge/policy-bundles/current/rules":
		if r.Header.Get("authorization") == "" {
			answer(401, map[string]any{"error": "ORG_API_KEY_REQUIRED"})
			return
		}
		if version := r.URL.Query().Get("policy_version"); version != "" && version != PolicyVersion {
			answer(404, map[string]any{"error": "POLICY_BUNDLE_NOT_FOUND", "reason": "requested_policy_bundle_not_found"})
			return
		}
		answer(200, map[string]any{
			"bundle_id":      "b1",
			"policy_version": PolicyVersion,
			"bundle_digest":  "sha256:" + strings.Repeat("ab", 32),
			"core_abi":       3,
			"rules":          s.Rules,
		})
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
			requestID, _ := call.Input["requestId"].(string)
			request, _ := json.Marshal(call.Input) // map keys are sorted
			s.mu.Lock()
			defer s.mu.Unlock()
			if earlier, ok := s.proposals[requestID]; ok {
				if earlier.request != string(request) {
					answer(409, map[string]any{"error": "POLICY_IDEMPOTENCY_CONFLICT"})
					return
				}
				answer(200, earlier.answer)
				return
			}
			id := ProposalID
			if len(s.proposals) > 0 {
				id = fmt.Sprintf("proposal-%d", len(s.proposals)+1)
			}
			data := map[string]any{"data": map[string]any{
				"context":  context,
				"proposal": map[string]any{"id": id, "candidateDigest": "sha256:ab"},
				"status":   "PROPOSED",
			}}
			s.proposals[requestID] = proposed{request: string(request), answer: data}
			answer(200, data)
		default:
			answer(404, map[string]any{"error": "NOT_FOUND"})
		}
	default:
		answer(404, map[string]any{"error": "NOT_FOUND"})
	}
}
