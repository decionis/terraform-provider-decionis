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

func TestActivePolicyReadsTheRulesRouteOnly(t *testing.T) {
	fake := fakedecionis.New()
	defer fake.Close()
	fake.Rules = []map[string]any{{"rule_id": "escalate-large"}, {"rule_id": "approve-small"}}

	active, err := client.New(fake.URL+"/v1/", "dk_test", "", "test").ActivePolicy(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if active.PolicyVersion != fakedecionis.PolicyVersion || active.BundleID != "b1" || active.CoreABI != 3 ||
		active.BundleDigest != "sha256:"+strings.Repeat("ab", 32) {
		t.Fatalf("unexpected policy %+v", active)
	}
	if strings.Join(active.RuleIDs, ",") != "escalate-large,approve-small" ||
		active.RulesJSON != `[{"rule_id":"escalate-large"},{"rule_id":"approve-small"}]` {
		t.Fatalf("rules %v %s", active.RuleIDs, active.RulesJSON)
	}
	// One read of the rules route: nothing is signed and no issuance is recorded.
	requests := fake.Requests()
	if len(requests) != 1 ||
		requests[0].Method != "GET" ||
		requests[0].Path != "/v1/edge/policy-bundles/current/rules" ||
		requests[0].Authorization != "Bearer dk_test" {
		t.Fatalf("unexpected requests %+v", requests)
	}
}

func TestActivePolicyReadsANamedVersion(t *testing.T) {
	fake := fakedecionis.New()
	defer fake.Close()
	c := client.New(fake.URL, "dk_test", "", "test")

	if _, err := c.ActivePolicy(context.Background(), fakedecionis.PolicyVersion); err != nil {
		t.Fatal(err)
	}
	var apiErr *client.APIError
	if _, err := c.ActivePolicy(context.Background(), "payments 2027&x=1"); !errors.As(err, &apiErr) ||
		apiErr.Status != 404 || apiErr.Code != "POLICY_BUNDLE_NOT_FOUND" {
		t.Fatalf("an unknown version: %v", err)
	}
	requests := fake.Requests()
	if len(requests) != 2 ||
		requests[0].Path != "/v1/edge/policy-bundles/current/rules?policy_version=payments-2026.12" ||
		requests[1].Path != "/v1/edge/policy-bundles/current/rules?policy_version=payments+2027%26x%3D1" {
		t.Fatalf("unexpected requests %+v", requests)
	}
}

func TestActivePolicyNeedsAnAPIKey(t *testing.T) {
	fake := fakedecionis.New()
	defer fake.Close()
	if _, err := client.New(fake.URL, "", "pt_test", "test").ActivePolicy(context.Background(), ""); err == nil {
		t.Fatal("expected an error without api_key")
	}
	if len(fake.Requests()) != 0 {
		t.Fatal("nothing should be sent without api_key")
	}
}

func TestJWKSNeedsNoCredentials(t *testing.T) {
	fake := fakedecionis.New()
	defer fake.Close()
	set, err := client.New(fake.URL, "", "", "test").JWKS(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Keys) != 1 || set.Keys[0].Kid != fakedecionis.Kid || !strings.Contains(string(set.Raw), fakedecionis.Kid) {
		t.Fatalf("unexpected key set %+v", set)
	}
	if requests := fake.Requests(); len(requests) != 1 || requests[0].Authorization != "" {
		t.Fatalf("unexpected requests %+v", requests)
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

func TestRequestIDFollowsEveryInputOfTheRequest(t *testing.T) {
	uuid := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-5[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	sandbox := client.Target{Environment: "sandbox", PolicyID: policyID}
	candidate := map[string]any{"title": "a"}
	base := client.RequestID(sandbox, "r1", candidate, "Raise the CFO threshold")
	if !uuid.MatchString(base) {
		t.Fatalf("not a UUID: %s", base)
	}
	if client.RequestID(sandbox, "r1", map[string]any{"title": "a"}, "Raise the CFO threshold") != base ||
		client.RequestID(sandbox, "r1", candidate, "  Raise the CFO threshold\n") != base {
		t.Fatal("the same request must keep its request id")
	}
	for what, other := range map[string]string{
		"candidate":   client.RequestID(sandbox, "r1", map[string]any{"title": "b"}, "Raise the CFO threshold"),
		"base":        client.RequestID(sandbox, "r2", candidate, "Raise the CFO threshold"),
		"rationale":   client.RequestID(sandbox, "r1", candidate, "Lower the CFO threshold"),
		"environment": client.RequestID(client.Target{Environment: "production", PolicyID: policyID}, "r1", candidate, "Raise the CFO threshold"),
		"policy":      client.RequestID(client.Target{Environment: "sandbox", PolicyID: "another-policy"}, "r1", candidate, "Raise the CFO threshold"),
	} {
		if other == base {
			t.Errorf("a changed %s must change the request id", what)
		}
	}
}

// Decionis refuses a reused request id with a different request. A changed rationale alone is a
// new request, so it is a new proposal rather than a conflict.
func TestARationaleOnlyChangeIsANewRequest(t *testing.T) {
	fake := fakedecionis.New()
	defer fake.Close()
	c := client.New(fake.URL, "", "pt_test", "test")
	candidate := json.RawMessage(`{"title":"Agent payments","encoded":null}`)
	target := client.Target{Environment: "sandbox", PolicyID: policyID}

	first, err := c.Propose(context.Background(), target, candidate, "Raise the CFO threshold")
	if err != nil {
		t.Fatal(err)
	}
	second, err := c.Propose(context.Background(), target, candidate, "Raise the CFO threshold for treasury")
	if err != nil {
		t.Fatalf("a rationale-only change must not conflict: %v", err)
	}
	if second.RequestID == first.RequestID || second.ID == first.ID {
		t.Fatalf("expected a new request and proposal, got %+v and %+v", first, second)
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
