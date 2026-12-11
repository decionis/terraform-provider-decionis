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

// computedString is a read-only string attribute.
func computedString(markdown string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: plain(markdown), MarkdownDescription: markdown}
}

// computedStringList is a read-only list of strings.
func computedStringList(markdown string) schema.ListAttribute {
	return schema.ListAttribute{
		Computed:            true,
		ElementType:         types.StringType,
		Description:         plain(markdown),
		MarkdownDescription: markdown,
	}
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
		Description:         plain(activePolicyDescription),
		MarkdownDescription: activePolicyDescription,
		Attributes: map[string]schema.Attribute{
			"policy_version": computedString("The active policy version: the version of the bundle Decionis would issue now."),
			"bundle_id":      computedString("The active bundle's id."),
			"core_abi": schema.Int64Attribute{
				Computed:            true,
				Description:         "The oldest edge module ABI that can read the bundle.",
				MarkdownDescription: "The oldest edge module ABI that can read the bundle.",
			},
			"rule_ids": computedStringList("The `rule_id` of each rule, in bundle order. A rule without a `rule_id` is left out."),
			"rules_json": computedString("The active bundle's rules as a JSON array, in bundle order, or `[]` when it holds none. " +
				"Decode it with `jsondecode()`. It is unsigned: an edge module cannot load it."),
		},
	}
}

const activePolicyDescription = "The policy Decionis enforces now: the rules of the active policy bundle, from " +
	"`GET /v1/edge/policy-bundles/current/rules`. It reads the bundle the signed issuance route would issue now. " +
	"Reading signs nothing and records no bundle issuance, so a `terraform plan` leaves no issuance in the workspace's audit trail. " +
	"Use the rules to inspect or check policy in Terraform. Data planes do not load them: they fetch the signed bundle themselves and verify it against `decionis_policy_bundle_jwks`.\n\n" +
	"Takes no arguments. Needs the provider `api_key`: an organization API key with `policy:read`, for an organization licensed for the edge evaluator. " +
	"Without the entitlement Decionis answers `403 EDGE_EVALUATOR_NOT_ENTITLED`."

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
		Description:         plain(bundleJWKSDescription),
		MarkdownDescription: bundleJWKSDescription,
		Attributes: map[string]schema.Attribute{
			"keys_json": computedString("The key set document exactly as served, as JSON. Decode it with `jsondecode()`."),
			"kids":      computedStringList("The key ids (`kid`), in the order the key set lists them."),
		},
	}
}

const bundleJWKSDescription = "The public key set Decionis signs policy bundles with, from " +
	"`GET /.well-known/decionis-policy-bundle-jwks.json`. Data planes that verify bundles offline pin these keys.\n\n" +
	"Takes no arguments and needs no credentials: it sends neither `api_key` nor `policy_token`."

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
