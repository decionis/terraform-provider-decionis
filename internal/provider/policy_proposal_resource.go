package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/decionis/terraform-provider-decionis/internal/client"
)

// policyProposalResource opens a proposal: creating it proposes, and nothing else is possible.
// A changed candidate is a new proposal. Destroying it forgets it; the proposal stays in
// Decionis as a record, for a person to accept or reject.
type policyProposalResource struct{ configured *Configured }

type policyProposalModel struct {
	ID              types.String `tfsdk:"id"`
	PolicyID        types.String `tfsdk:"policy_id"`
	Environment     types.String `tfsdk:"environment"`
	Content         types.String `tfsdk:"content"`
	Rationale       types.String `tfsdk:"rationale"`
	RevisionID      types.String `tfsdk:"revision_id"`
	RequestID       types.String `tfsdk:"request_id"`
	Status          types.String `tfsdk:"status"`
	CandidateDigest types.String `tfsdk:"candidate_digest"`
	WorkspaceURL    types.String `tfsdk:"workspace_url"`
}

func newPolicyProposalResource() resource.Resource { return &policyProposalResource{} }

func (r *policyProposalResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_policy_proposal"
}

func (r *policyProposalResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	kept := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	argument := func(markdown string) schema.StringAttribute {
		return schema.StringAttribute{Required: true, Description: plain(markdown), MarkdownDescription: markdown, PlanModifiers: replace}
	}
	recorded := func(markdown string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: plain(markdown), MarkdownDescription: markdown, PlanModifiers: kept}
	}
	resp.Schema = schema.Schema{
		Description:         plain(policyProposalDescription),
		MarkdownDescription: policyProposalDescription,
		Attributes: map[string]schema.Attribute{
			"id":          recorded("The proposal id Decionis assigned."),
			"policy_id":   argument("The id of the workspace policy to propose a change to. The policy must be in the `DRAFT` state. Changing it forces a new proposal."),
			"environment": argument("The policy's environment: `sandbox` or `production`. Decionis rejects any other value. Changing it forces a new proposal."),
			"content": argument("The full candidate `PolicyContent` document as JSON, for example `jsonencode(yamldecode(file(\"policy.yaml\")).content)`. " +
				"The provider checks that it is JSON when it creates the proposal, and Decionis validates it as it validates any proposal. " +
				"Changing it forces a new proposal, even when only the formatting changes, so build it with `jsonencode()`."),
			"rationale":        argument("Why the change is proposed, 1 to 2000 characters. Reviewers see it in the workspace. Changing it forces a new proposal, even when nothing else changed."),
			"revision_id":      recorded("The policy revision the proposal was made against: the policy's current revision when the proposal was created."),
			"request_id":       recorded("The idempotency id the proposal was sent with. It is derived from `policy_id`, `environment`, `revision_id`, the candidate `content` and the trimmed `rationale`, so a retried apply records one proposal. It is set when the proposal is created and never recomputed."),
			"status":           recorded("The proposal's status when it was created, usually `PROPOSED`. The provider does not refresh it: an acceptance or rejection in the workspace does not show here."),
			"candidate_digest": recorded("The digest Decionis recorded for the candidate content."),
			"workspace_url":    recorded("Where a person reviews the proposal and accepts or rejects it: the provider `workspace_url` joined with the path Decionis returned."),
		},
	}
}

const policyProposalDescription = "A proposal to change a workspace policy. Creating it reads the policy's current revision " +
	"(`policy:authoring:read`) and proposes `content` against it (`policy:authoring:propose`), through " +
	"`POST /v1/public/policy-worktools/call`. A person accepts or rejects the proposal in the Decionis workspace. " +
	"The resource can never accept, approve, publish or activate a policy.\n\n" +
	"Needs the provider `policy_token`. Decionis accepts proposals only for a policy in the `DRAFT` state, against its current revision; " +
	"otherwise it answers `409 POLICY_PROPOSAL_STALE`.\n\n" +
	"- **Changes.** Every argument forces a new proposal. The resource is never updated in place.\n" +
	"- **Refresh.** The provider does not read the proposal back. Its attributes describe the proposal as it was created.\n" +
	"- **Destroy.** `terraform destroy`, or a replacement, removes the proposal from Terraform state only. " +
	"The proposal stays in Decionis; reject it in the workspace if it should not go ahead.\n" +
	"- **Retries.** The request id is derived from every input of the request: the policy and its environment, the base revision, " +
	"the candidate and the rationale. Decionis replays a repeated request, so applying the same inputs against the same revision again " +
	"returns the same proposal. Any changed input, the rationale included, is a new proposal.\n" +
	"- **Import.** Not supported."

func (r *policyProposalResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	configured, ok := req.ProviderData.(*Configured)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("got %T", req.ProviderData))
		return
	}
	r.configured = configured
}

func (r *policyProposalResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan policyProposalModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !json.Valid([]byte(plan.Content.ValueString())) {
		resp.Diagnostics.AddAttributeError(path.Root("content"), "Not JSON", "content is the candidate PolicyContent as JSON.")
		return
	}
	proposal, err := r.configured.Client.Propose(
		ctx,
		client.Target{Environment: plan.Environment.ValueString(), PolicyID: plan.PolicyID.ValueString()},
		json.RawMessage(plan.Content.ValueString()),
		plan.Rationale.ValueString(),
	)
	if err != nil {
		resp.Diagnostics.AddError("Could not propose the policy change", err.Error())
		return
	}
	link, err := url.Parse(r.configured.WorkspaceURL)
	if err == nil {
		var relative *url.URL
		relative, err = url.Parse(proposal.WorkspacePath)
		if err == nil {
			link = link.ResolveReference(relative)
		}
	}
	if err != nil {
		resp.Diagnostics.AddError("Unreadable workspace link", err.Error())
		return
	}
	plan.ID = types.StringValue(proposal.ID)
	plan.RevisionID = types.StringValue(proposal.RevisionID)
	plan.RequestID = types.StringValue(proposal.RequestID)
	plan.Status = types.StringValue(proposal.Status)
	plan.CandidateDigest = types.StringValue(proposal.CandidateDigest)
	plan.WorkspaceURL = types.StringValue(link.String())
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Read keeps the state: a proposal is a record, and its outcome is decided in the workspace.
func (r *policyProposalResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state policyProposalModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update is never planned: every input forces a new proposal.
func (r *policyProposalResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Proposals do not change", "A changed candidate is a new proposal.")
}

// Delete forgets the proposal. It stays in Decionis for a person to accept or reject.
func (r *policyProposalResource) Delete(_ context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.AddWarning(
		"The proposal stays in Decionis",
		"Terraform no longer tracks it. Reject it in the Decionis workspace if it should not go ahead.",
	)
}
