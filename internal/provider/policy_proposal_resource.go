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
	resp.Schema = schema.Schema{
		Description: "A proposal to change a workspace policy. Creating it proposes; a person accepts or rejects it in the Decionis workspace. It can never accept, approve, publish or activate a policy.",
		Attributes: map[string]schema.Attribute{
			"id":          schema.StringAttribute{Computed: true, Description: "The proposal id.", PlanModifiers: kept},
			"policy_id":   schema.StringAttribute{Required: true, Description: "The workspace policy.", PlanModifiers: replace},
			"environment": schema.StringAttribute{Required: true, Description: "sandbox or production.", PlanModifiers: replace},
			"content": schema.StringAttribute{
				Required:      true,
				Description:   "The candidate PolicyContent as JSON, for example jsonencode(yamldecode(file(\"policy.yaml\")).content).",
				PlanModifiers: replace,
			},
			"rationale":        schema.StringAttribute{Required: true, Description: "Why the change is proposed.", PlanModifiers: replace},
			"revision_id":      schema.StringAttribute{Computed: true, Description: "The revision the proposal was made against.", PlanModifiers: kept},
			"request_id":       schema.StringAttribute{Computed: true, Description: "The idempotency id the proposal was sent with.", PlanModifiers: kept},
			"status":           schema.StringAttribute{Computed: true, Description: "The status when proposed.", PlanModifiers: kept},
			"candidate_digest": schema.StringAttribute{Computed: true, Description: "The digest Decionis recorded for the candidate.", PlanModifiers: kept},
			"workspace_url":    schema.StringAttribute{Computed: true, Description: "Where a person reviews and accepts the proposal.", PlanModifiers: kept},
		},
	}
}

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
