// Package provider is the Decionis Terraform provider. It reads the active policy and the bundle
// key set, and opens policy proposals. It never accepts, approves, publishes or activates a
// policy: a person does that in the Decionis workspace.
package provider

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/decionis/terraform-provider-decionis/internal/client"
)

// Configured is what resources and data sources receive from the provider.
type Configured struct {
	Client       *client.Client
	WorkspaceURL string
}

type decionisProvider struct{ version string }

type providerModel struct {
	APIURL       types.String `tfsdk:"api_url"`
	APIKey       types.String `tfsdk:"api_key"`
	PolicyToken  types.String `tfsdk:"policy_token"`
	WorkspaceURL types.String `tfsdk:"workspace_url"`
}

// New returns the provider factory providerserver serves.
func New(version string) func() provider.Provider {
	return func() provider.Provider { return &decionisProvider{version: version} }
}

func (p *decionisProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "decionis"
	resp.Version = p.version
}

func (p *decionisProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Read the policy Decionis enforces and open policy proposals. A person accepts proposals in the Decionis workspace.",
		Attributes: map[string]schema.Attribute{
			"api_url": schema.StringAttribute{
				Optional:    true,
				Description: "Decionis API origin. Defaults to DECIONIS_API_URL, then " + client.DefaultAPIURL + ".",
			},
			"api_key": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "Organization API key with policy:read, for decionis_active_policy. Defaults to DECIONIS_API_KEY.",
			},
			"policy_token": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "Delegated policy token with policy:authoring:read and policy:authoring:propose, for decionis_policy_proposal. Defaults to DECIONIS_POLICY_TOKEN.",
			},
			"workspace_url": schema.StringAttribute{
				Optional:    true,
				Description: "Decionis workspace origin, for proposal links. Defaults to " + client.DefaultWorkspaceURL + ".",
			},
		},
	}
}

func (p *decionisProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	pick := func(value types.String, env, fallback string) string {
		if !value.IsNull() && !value.IsUnknown() && value.ValueString() != "" {
			return value.ValueString()
		}
		if env != "" {
			if found := os.Getenv(env); found != "" {
				return found
			}
		}
		return fallback
	}
	configured := &Configured{
		Client: client.New(
			pick(config.APIURL, "DECIONIS_API_URL", client.DefaultAPIURL),
			pick(config.APIKey, "DECIONIS_API_KEY", ""),
			pick(config.PolicyToken, "DECIONIS_POLICY_TOKEN", ""),
			p.version,
		),
		WorkspaceURL: pick(config.WorkspaceURL, "", client.DefaultWorkspaceURL),
	}
	resp.DataSourceData = configured
	resp.ResourceData = configured
}

func (p *decionisProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{newPolicyProposalResource}
}

func (p *decionisProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{newActivePolicyDataSource, newBundleJWKSDataSource}
}
