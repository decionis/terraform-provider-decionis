package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func configuredFrom(data any, diagnostics interface{ AddError(string, string) }) *Configured {
	if data == nil {
		return nil
	}
	configured, ok := data.(*Configured)
	if !ok {
		diagnostics.AddError("Unexpected provider data", fmt.Sprintf("got %T", data))
		return nil
	}
	return configured
}

// activePolicyDataSource reads the policy Decionis enforces now, from the active bundle's rules.
type activePolicyDataSource struct{ configured *Configured }

type activePolicyModel struct {
	PolicyVersion types.String `tfsdk:"policy_version"`
	BundleID      types.String `tfsdk:"bundle_id"`
	CoreABI       types.Int64  `tfsdk:"core_abi"`
	RuleIDs       types.List   `tfsdk:"rule_ids"`
	RulesJSON     types.String `tfsdk:"rules_json"`
}

func newActivePolicyDataSource() datasource.DataSource { return &activePolicyDataSource{} }

func (d *activePolicyDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_active_policy"
}

func (d *activePolicyDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The policy Decionis enforces now: the rules of the active bundle, read from GET /v1/edge/policy-bundles/current/rules. Reading signs nothing and records no bundle issuance. Needs api_key with policy:read and the edge evaluator entitlement.",
		Attributes: map[string]schema.Attribute{
			"policy_version": schema.StringAttribute{Computed: true, Description: "The active policy version."},
			"bundle_id":      schema.StringAttribute{Computed: true, Description: "The active bundle's id."},
			"core_abi":       schema.Int64Attribute{Computed: true, Description: "The oldest edge module ABI that reads the bundle."},
			"rule_ids":       schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The rule ids, in bundle order."},
			"rules_json":     schema.StringAttribute{Computed: true, Description: "The active bundle's rules as JSON."},
		},
	}
}

func (d *activePolicyDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configured = configuredFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *activePolicyDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	active, err := d.configured.Client.ActivePolicy(ctx, "")
	if err != nil {
		resp.Diagnostics.AddError("Could not read the active policy", err.Error())
		return
	}
	ids, diagnostics := types.ListValueFrom(ctx, types.StringType, active.RuleIDs)
	resp.Diagnostics.Append(diagnostics...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &activePolicyModel{
		PolicyVersion: types.StringValue(active.PolicyVersion),
		BundleID:      types.StringValue(active.BundleID),
		CoreABI:       types.Int64Value(active.CoreABI),
		RuleIDs:       ids,
		RulesJSON:     types.StringValue(active.RulesJSON),
	})...)
}

// bundleJWKSDataSource reads the published key set policy bundles are signed with.
type bundleJWKSDataSource struct{ configured *Configured }

type bundleJWKSModel struct {
	KeysJSON types.String `tfsdk:"keys_json"`
	Kids     types.List   `tfsdk:"kids"`
}

func newBundleJWKSDataSource() datasource.DataSource { return &bundleJWKSDataSource{} }

func (d *bundleJWKSDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_policy_bundle_jwks"
}

func (d *bundleJWKSDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The public key set Decionis signs policy bundles with, for data planes that verify bundles offline. Needs no credentials.",
		Attributes: map[string]schema.Attribute{
			"keys_json": schema.StringAttribute{Computed: true, Description: "The key set document as served."},
			"kids":      schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The key ids."},
		},
	}
}

func (d *bundleJWKSDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.configured = configuredFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *bundleJWKSDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	set, err := d.configured.Client.JWKS(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Could not read the policy bundle key set", err.Error())
		return
	}
	kids := make([]string, 0, len(set.Keys))
	for _, key := range set.Keys {
		kids = append(kids, key.Kid)
	}
	list, diagnostics := types.ListValueFrom(ctx, types.StringType, kids)
	resp.Diagnostics.Append(diagnostics...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &bundleJWKSModel{
		KeysJSON: types.StringValue(string(set.Raw)),
		Kids:     list,
	})...)
}
