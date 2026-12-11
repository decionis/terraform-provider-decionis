package provider_test

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/decionis/terraform-provider-decionis/internal/fakedecionis"
	"github.com/decionis/terraform-provider-decionis/internal/provider"
)

// The provider is driven over the plugin protocol, as Terraform drives it, against a fake
// Decionis. No Terraform binary or network is needed.

func objectOf(names ...string) tftypes.Object {
	types := map[string]tftypes.Type{}
	for _, name := range names {
		types[name] = tftypes.String
	}
	return tftypes.Object{AttributeTypes: types}
}

func dynamic(t *testing.T, typ tftypes.Type, values map[string]tftypes.Value) *tfprotov6.DynamicValue {
	t.Helper()
	var raw any // a null object when values is nil
	if values != nil {
		raw = values
	}
	value, err := tfprotov6.NewDynamicValue(typ, tftypes.NewValue(typ, raw))
	if err != nil {
		t.Fatal(err)
	}
	return &value
}

func noErrors(t *testing.T, what string, diagnostics []*tfprotov6.Diagnostic) {
	t.Helper()
	for _, diagnostic := range diagnostics {
		if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("%s: %s: %s", what, diagnostic.Summary, diagnostic.Detail)
		}
	}
}

func decode(t *testing.T, typ tftypes.Type, value *tfprotov6.DynamicValue) map[string]tftypes.Value {
	t.Helper()
	raw, err := value.Unmarshal(typ)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]tftypes.Value{}
	if err := raw.As(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func str(t *testing.T, value tftypes.Value) string {
	t.Helper()
	var out string
	if err := value.As(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func configured(t *testing.T, fake *fakedecionis.Server) tfprotov6.ProviderServer {
	t.Helper()
	server, err := providerserver.NewProtocol6WithError(provider.New("test")())()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	schema, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	noErrors(t, "schema", schema.Diagnostics)
	typ := objectOf("api_url", "api_key", "policy_token", "workspace_url")
	response, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{
		Config: dynamic(t, typ, map[string]tftypes.Value{
			"api_url":       tftypes.NewValue(tftypes.String, fake.URL),
			"api_key":       tftypes.NewValue(tftypes.String, "dk_test"),
			"policy_token":  tftypes.NewValue(tftypes.String, "pt_test"),
			"workspace_url": tftypes.NewValue(tftypes.String, "https://decionis.test"),
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	noErrors(t, "configure", response.Diagnostics)
	return server
}

func TestTheProviderServesOneResourceAndTwoDataSources(t *testing.T) {
	server, err := providerserver.NewProtocol6WithError(provider.New("test")())()
	if err != nil {
		t.Fatal(err)
	}
	schema, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	noErrors(t, "schema", schema.Diagnostics)
	if len(schema.ResourceSchemas) != 1 || schema.ResourceSchemas["decionis_policy_proposal"] == nil {
		t.Fatalf("resources: %v", schema.ResourceSchemas)
	}
	if len(schema.DataSourceSchemas) != 2 ||
		schema.DataSourceSchemas["decionis_active_policy"] == nil ||
		schema.DataSourceSchemas["decionis_policy_bundle_jwks"] == nil {
		t.Fatalf("data sources: %v", schema.DataSourceSchemas)
	}
	for _, attribute := range schema.ResourceSchemas["decionis_policy_proposal"].Block.Attributes {
		if attribute.Required && !strings.Contains("policy_id environment content rationale", attribute.Name) {
			t.Fatalf("unexpected input %s", attribute.Name)
		}
	}
}

func TestCreatingAProposalProposesAndLinksTheWorkspace(t *testing.T) {
	fake := fakedecionis.New()
	defer fake.Close()
	server := configured(t, fake)
	typ := objectOf("id", "policy_id", "environment", "content", "rationale", "revision_id",
		"request_id", "status", "candidate_digest", "workspace_url")
	inputs := map[string]tftypes.Value{
		"policy_id":   tftypes.NewValue(tftypes.String, "3f0c1a52-7b1e-4c8a-9d2f-6a5b4c3d2e10"),
		"environment": tftypes.NewValue(tftypes.String, "sandbox"),
		"content":     tftypes.NewValue(tftypes.String, `{"title":"Agent payments","encoded":null}`),
		"rationale":   tftypes.NewValue(tftypes.String, "Raise the CFO threshold"),
	}
	with := func(computed tftypes.Value) map[string]tftypes.Value {
		values := map[string]tftypes.Value{}
		for name := range typ.AttributeTypes {
			if input, ok := inputs[name]; ok {
				values[name] = input
			} else {
				values[name] = computed
			}
		}
		return values
	}
	response, err := server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{
		TypeName:     "decionis_policy_proposal",
		PriorState:   dynamic(t, typ, nil),
		PlannedState: dynamic(t, typ, with(tftypes.NewValue(tftypes.String, tftypes.UnknownValue))),
		Config:       dynamic(t, typ, with(tftypes.NewValue(tftypes.String, nil))),
	})
	if err != nil {
		t.Fatal(err)
	}
	noErrors(t, "apply", response.Diagnostics)
	state := decode(t, typ, response.NewState)
	if str(t, state["id"]) != fakedecionis.ProposalID ||
		str(t, state["status"]) != "PROPOSED" ||
		str(t, state["revision_id"]) != fakedecionis.RevisionID ||
		str(t, state["workspace_url"]) != "https://decionis.test/workspace?view=policies&policy=p" {
		t.Fatalf("unexpected state %v", state)
	}
	var operations []string
	for _, request := range fake.Requests() {
		operations = append(operations, request.Operation)
	}
	if strings.Join(operations, ",") != "read,propose" {
		t.Fatalf("expected read then propose, got %v", operations)
	}
}

func TestDataSourcesReadTheActiveRulesAndTheKeySet(t *testing.T) {
	fake := fakedecionis.New()
	defer fake.Close()
	fake.Rules = []map[string]any{{"rule_id": "approve-small"}}
	server := configured(t, fake)
	ctx := context.Background()

	jwksType := tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"keys_json": tftypes.String, "kids": tftypes.List{ElementType: tftypes.String},
	}}
	jwks, err := server.ReadDataSource(ctx, &tfprotov6.ReadDataSourceRequest{
		TypeName: "decionis_policy_bundle_jwks",
		Config: dynamic(t, jwksType, map[string]tftypes.Value{
			"keys_json": tftypes.NewValue(tftypes.String, nil),
			"kids":      tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil),
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	noErrors(t, "jwks", jwks.Diagnostics)
	if !strings.Contains(str(t, decode(t, jwksType, jwks.State)["keys_json"]), fakedecionis.Kid) {
		t.Fatal("the key set should name the fake's key")
	}

	activeType := tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"policy_version": tftypes.String, "bundle_id": tftypes.String, "core_abi": tftypes.Number,
		"rule_ids": tftypes.List{ElementType: tftypes.String}, "rules_json": tftypes.String,
	}}
	active, err := server.ReadDataSource(ctx, &tfprotov6.ReadDataSourceRequest{
		TypeName: "decionis_active_policy",
		Config: dynamic(t, activeType, map[string]tftypes.Value{
			"policy_version": tftypes.NewValue(tftypes.String, nil),
			"bundle_id":      tftypes.NewValue(tftypes.String, nil),
			"core_abi":       tftypes.NewValue(tftypes.Number, nil),
			"rule_ids":       tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil),
			"rules_json":     tftypes.NewValue(tftypes.String, nil),
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	noErrors(t, "active policy", active.Diagnostics)
	state := decode(t, activeType, active.State)
	if str(t, state["policy_version"]) != fakedecionis.PolicyVersion || str(t, state["rules_json"]) != `[{"rule_id":"approve-small"}]` {
		t.Fatalf("unexpected active policy %v", state)
	}
	// The data source reads the rules route; it never asks for a signed bundle, so no issuance.
	var paths []string
	for _, request := range fake.Requests() {
		paths = append(paths, request.Path)
	}
	if strings.Join(paths, ",") != "/.well-known/decionis-policy-bundle-jwks.json,/v1/edge/policy-bundles/current/rules" {
		t.Fatalf("unexpected requests %v", paths)
	}
}

// terraform destroy (and a replacement's destroy step) forgets the proposal: it calls nothing,
// leaves the proposal in Decionis for a person to accept or reject, and says so.
func TestDestroyingAProposalForgetsItAndCallsNothing(t *testing.T) {
	fake := fakedecionis.New()
	defer fake.Close()
	server := configured(t, fake)
	typ := objectOf("id", "policy_id", "environment", "content", "rationale", "revision_id",
		"request_id", "status", "candidate_digest", "workspace_url")
	prior := map[string]tftypes.Value{}
	for name := range typ.AttributeTypes {
		prior[name] = tftypes.NewValue(tftypes.String, "recorded-"+name)
	}
	response, err := server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{
		TypeName:     "decionis_policy_proposal",
		PriorState:   dynamic(t, typ, prior),
		PlannedState: dynamic(t, typ, nil),
		Config:       dynamic(t, typ, nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	noErrors(t, "destroy", response.Diagnostics)
	state, err := response.NewState.Unmarshal(typ)
	if err != nil {
		t.Fatal(err)
	}
	if !state.IsNull() {
		t.Fatalf("destroy kept state %v", state)
	}
	warned := false
	for _, diagnostic := range response.Diagnostics {
		warned = warned || (diagnostic.Severity == tfprotov6.DiagnosticSeverityWarning &&
			strings.Contains(diagnostic.Summary, "stays in Decionis"))
	}
	if !warned {
		t.Fatalf("destroy did not warn that the proposal stays: %v", response.Diagnostics)
	}
	if requests := fake.Requests(); len(requests) != 0 {
		t.Fatalf("destroy called Decionis: %v", requests)
	}
}

func proposalType() tftypes.Object {
	return objectOf("id", "policy_id", "environment", "content", "rationale", "revision_id",
		"request_id", "status", "candidate_digest", "workspace_url")
}

func proposalInputs(rationale string) map[string]tftypes.Value {
	return map[string]tftypes.Value{
		"policy_id":   tftypes.NewValue(tftypes.String, "3f0c1a52-7b1e-4c8a-9d2f-6a5b4c3d2e10"),
		"environment": tftypes.NewValue(tftypes.String, "sandbox"),
		"content":     tftypes.NewValue(tftypes.String, `{"title":"Agent payments","encoded":null}`),
		"rationale":   tftypes.NewValue(tftypes.String, rationale),
	}
}

// withInputs fills every attribute that is not an input with computed.
func withInputs(inputs map[string]tftypes.Value, computed tftypes.Value) map[string]tftypes.Value {
	values := map[string]tftypes.Value{}
	for name := range proposalType().AttributeTypes {
		if input, ok := inputs[name]; ok {
			values[name] = input
		} else {
			values[name] = computed
		}
	}
	return values
}

func createProposal(t *testing.T, server tfprotov6.ProviderServer, rationale string) map[string]tftypes.Value {
	t.Helper()
	typ := proposalType()
	inputs := proposalInputs(rationale)
	response, err := server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{
		TypeName:     "decionis_policy_proposal",
		PriorState:   dynamic(t, typ, nil),
		PlannedState: dynamic(t, typ, withInputs(inputs, tftypes.NewValue(tftypes.String, tftypes.UnknownValue))),
		Config:       dynamic(t, typ, withInputs(inputs, tftypes.NewValue(tftypes.String, nil))),
	})
	if err != nil {
		t.Fatal(err)
	}
	noErrors(t, "apply", response.Diagnostics)
	return decode(t, typ, response.NewState)
}

func planProposal(t *testing.T, server tfprotov6.ProviderServer, prior map[string]tftypes.Value, rationale string) *tfprotov6.PlanResourceChangeResponse {
	t.Helper()
	typ := proposalType()
	inputs := proposalInputs(rationale)
	proposed := map[string]tftypes.Value{}
	for name, value := range prior {
		proposed[name] = value
	}
	for name, value := range inputs {
		proposed[name] = value
	}
	response, err := server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{
		TypeName:         "decionis_policy_proposal",
		PriorState:       dynamic(t, typ, prior),
		ProposedNewState: dynamic(t, typ, proposed),
		Config:           dynamic(t, typ, withInputs(inputs, tftypes.NewValue(tftypes.String, nil))),
	})
	if err != nil {
		t.Fatal(err)
	}
	noErrors(t, "plan", response.Diagnostics)
	return response
}

// A changed rationale alone plans a replacement, and the new proposal is a new request: Decionis
// does not refuse it as a reused request id (409 POLICY_IDEMPOTENCY_CONFLICT).
func TestARationaleOnlyChangeOpensANewProposal(t *testing.T) {
	fake := fakedecionis.New()
	defer fake.Close()
	server := configured(t, fake)
	first := createProposal(t, server, "Raise the CFO threshold")

	plan := planProposal(t, server, first, "Raise the CFO threshold for treasury")
	replaces := false
	for _, path := range plan.RequiresReplace {
		replaces = replaces || path.String() == tftypes.NewAttributePath().WithAttributeName("rationale").String()
	}
	if !replaces {
		t.Fatalf("a changed rationale must replace the proposal, got %v", plan.RequiresReplace)
	}

	second := createProposal(t, server, "Raise the CFO threshold for treasury")
	if str(t, second["request_id"]) == str(t, first["request_id"]) || str(t, second["id"]) == str(t, first["id"]) {
		t.Fatalf("expected a new request and proposal: %v then %v", first, second)
	}
}

// A proposal already in state keeps its recorded attributes, whatever request id derivation it
// was created with: an unchanged configuration plans no change and calls nothing.
func TestAnUnchangedProposalPlansNoChange(t *testing.T) {
	fake := fakedecionis.New()
	defer fake.Close()
	server := configured(t, fake)
	typ := proposalType()
	prior := withInputs(proposalInputs("Raise the CFO threshold"), tftypes.Value{})
	for name, value := range map[string]string{
		"id":               fakedecionis.ProposalID,
		"revision_id":      fakedecionis.RevisionID,
		"request_id":       "00000000-0000-5000-8000-000000000000", // as an earlier release derived it
		"status":           "PROPOSED",
		"candidate_digest": "sha256:ab",
		"workspace_url":    "https://decionis.test/workspace?view=policies&policy=p",
	} {
		prior[name] = tftypes.NewValue(tftypes.String, value)
	}

	read, err := server.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{
		TypeName:     "decionis_policy_proposal",
		CurrentState: dynamic(t, typ, prior),
	})
	if err != nil {
		t.Fatal(err)
	}
	noErrors(t, "read", read.Diagnostics)
	refreshed := decode(t, typ, read.NewState)

	plan := planProposal(t, server, refreshed, "Raise the CFO threshold")
	if len(plan.RequiresReplace) != 0 {
		t.Fatalf("an unchanged proposal must not be replaced: %v", plan.RequiresReplace)
	}
	planned := decode(t, typ, plan.PlannedState)
	for name, value := range prior {
		if !planned[name].Equal(value) {
			t.Errorf("%s: planned %v, state %v", name, planned[name], value)
		}
	}
	if requests := fake.Requests(); len(requests) != 0 {
		t.Fatalf("refresh and plan called Decionis: %v", requests)
	}
}
