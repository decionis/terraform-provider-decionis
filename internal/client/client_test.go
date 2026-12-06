package client_test

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/decionis/terraform-provider-decionis/internal/client"
	"github.com/decionis/terraform-provider-decionis/internal/fakedecionis"
)

const policyID = "3f0c1a52-7b1e-4c8a-9d2f-6a5b4c3d2e10"

func TestActiveBundleIsVerifiedAgainstTheKeySet(t *testing.T) {
	fake := fakedecionis.New()
	defer fake.Close()
	fake.Rules = []map[string]any{{"rule_id": "escalate-large"}, {"rule_id": "approve-small"}}

	active, err := client.New(fake.URL+"/v1/", "dk_test", "", "test").ActiveBundle(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if active.PolicyVersion != "payments-2026.12" || active.BundleID != "b1" || active.CoreABI != 3 {
		t.Fatalf("unexpected bundle %+v", active)
	}
	if strings.Join(active.RuleIDs, ",") != "escalate-large,approve-small" {
		t.Fatalf("rule ids %v", active.RuleIDs)
	}
	requests := fake.Requests()
	if len(requests) != 2 ||
		requests[0].Path != "/v1/edge/policy-bundles/current?abi=12" ||
		requests[0].Authorization != "Bearer dk_test" ||
		requests[1].Path != "/.well-known/decionis-policy-bundle-jwks.json" ||
		requests[1].Authorization != "" {
		t.Fatalf("unexpected requests %+v", requests)
	}
}

func TestActiveBundleNeedsAnAPIKey(t *testing.T) {
	fake := fakedecionis.New()
	defer fake.Close()
	if _, err := client.New(fake.URL, "", "pt_test", "test").ActiveBundle(context.Background()); err == nil {
		t.Fatal("expected an error without api_key")
	}
	if len(fake.Requests()) != 0 {
		t.Fatal("nothing should be sent without api_key")
	}
}

func TestVerifiedClaimsRefusesForgedAndUnknownBundles(t *testing.T) {
	fake := fakedecionis.New()
	defer fake.Close()
	set, err := client.New(fake.URL, "", "", "test").JWKS(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	token := fake.SignedBundle()
	if _, err := client.VerifiedClaims(token, set); err != nil {
		t.Fatalf("a genuine bundle failed: %v", err)
	}
	parts := strings.Split(token, ".")
	forged := parts[0] + ".eyJwb2xpY3lfdmVyc2lvbiI6ImZvcmdlZCJ9." + parts[2]
	var apiErr *client.APIError
	if _, err := client.VerifiedClaims(forged, set); !errors.As(err, &apiErr) || apiErr.Code != "POLICY_BUNDLE_SIGNATURE_INVALID" {
		t.Fatalf("forged bundle: %v", err)
	}
	if _, err := client.VerifiedClaims(token, &client.JWKS{}); !errors.As(err, &apiErr) || apiErr.Code != "POLICY_BUNDLE_KEY_UNKNOWN" {
		t.Fatalf("unknown key: %v", err)
	}
}

func TestProposeReadsThenProposesAndNothingElse(t *testing.T) {
	fake := fakedecionis.New()
	defer fake.Close()
	c := client.New(fake.URL, "", "pt_test", "test")
	candidate := json.RawMessage(`{"title":"Agent payments","encoded":null}`)
	target := client.Target{Environment: "sandbox", PolicyID: policyID}

	proposal, err := c.Propose(context.Background(), target, candidate, "Raise the CFO threshold")
	if err != nil {
		t.Fatal(err)
	}
	if proposal.ID != fakedecionis.ProposalID || proposal.Status != "PROPOSED" ||
		proposal.RevisionID != fakedecionis.RevisionID || proposal.CandidateDigest != "sha256:ab" {
		t.Fatalf("unexpected proposal %+v", proposal)
	}
	requests := fake.Requests()
	if len(requests) != 2 || requests[0].Operation != "read" || requests[1].Operation != "propose" {
		t.Fatalf("expected read then propose, got %+v", requests)
	}
	input := requests[1].Input
	if input["revisionId"] != fakedecionis.RevisionID || input["expectedSequence"] != float64(4) ||
		input["requestId"] != proposal.RequestID || input["purpose"] != "policy-authoring" ||
		input["rationale"] != "Raise the CFO threshold" || requests[1].Authorization != "Bearer pt_test" {
		t.Fatalf("unexpected propose input %+v", input)
	}

	again, err := c.Propose(context.Background(), target, candidate, "Raise the CFO threshold")
	if err != nil || again.RequestID != proposal.RequestID {
		t.Fatalf("a retry should reuse the request id: %v %s %s", err, again.RequestID, proposal.RequestID)
	}
}

func TestRequestIDFollowsTheCandidateAndTheBase(t *testing.T) {
	uuid := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-5[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	base := client.RequestID(policyID, "r1", map[string]any{"title": "a"})
	if !uuid.MatchString(base) {
		t.Fatalf("not a UUID: %s", base)
	}
	if client.RequestID(policyID, "r1", map[string]any{"title": "a"}) != base ||
		client.RequestID(policyID, "r1", map[string]any{"title": "b"}) == base ||
		client.RequestID(policyID, "r2", map[string]any{"title": "a"}) == base {
		t.Fatal("the request id must follow the candidate and the base revision")
	}
}

func TestWorktoolsNeedAPolicyToken(t *testing.T) {
	fake := fakedecionis.New()
	defer fake.Close()
	_, err := client.New(fake.URL, "dk_test", "", "test").Read(context.Background(), client.Target{Environment: "sandbox", PolicyID: policyID})
	if err == nil || !strings.Contains(err.Error(), "policy_token") {
		t.Fatalf("expected a policy_token error, got %v", err)
	}
}
