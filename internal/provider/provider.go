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
		Description:         plain(providerDescription),
		MarkdownDescription: providerDescription,
		Attributes: map[string]schema.Attribute{
			"api_url": schema.StringAttribute{
				Optional:            true,
				Description:         plain(apiURLDescription),
				MarkdownDescription: apiURLDescription,
			},
			"api_key": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				Description:         plain(apiKeyDescription),
				MarkdownDescription: apiKeyDescription,
			},
			"policy_token": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				Description:         plain(policyTokenDescription),
				MarkdownDescription: policyTokenDescription,
			},
			"workspace_url": schema.StringAttribute{
				Optional:            true,
				Description:         plain(workspaceURLDescription),
				MarkdownDescription: workspaceURLDescription,
			},
		},
	}
}

const (
	providerDescription = "Reads the policy Decionis enforces and opens policy proposals. " +
		"A person accepts or rejects each proposal in the Decionis workspace: the provider can never accept, approve, publish or activate a policy. " +
		"Every argument is optional. An unset or empty argument falls back to its environment variable, then to its default."
	apiURLDescription = "Decionis API origin. A trailing `/` or `/v1` is ignored. " +
		"Defaults to the `DECIONIS_API_URL` environment variable, then `" + client.DefaultAPIURL + "`."
	apiKeyDescription = "Organization API key with the `policy:read` scope. Only `decionis_active_policy` uses it, and the organization also needs the edge evaluator entitlement. " +
		"Defaults to the `DECIONIS_API_KEY` environment variable. Sensitive: Terraform redacts it in plan output. A value written in configuration or passed as a variable is kept in your files and saved plans, so prefer the environment variable."
	policyTokenDescription = "Delegated policy token with the `policy:authoring:read` and `policy:authoring:propose` scopes, or a policy CI key. Only `decionis_policy_proposal` uses it. " +
		"A delegated policy token lasts one hour, so mint it just before `terraform apply`. " +
		"Defaults to the `DECIONIS_POLICY_TOKEN` environment variable. Sensitive: Terraform redacts it in plan output. Prefer the environment variable to a value in configuration."
	workspaceURLDescription = "Decionis workspace origin the provider builds proposal review links from. " +
		"Defaults to `" + client.DefaultWorkspaceURL + "`. Unlike the other arguments, it has no environment variable."
)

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
