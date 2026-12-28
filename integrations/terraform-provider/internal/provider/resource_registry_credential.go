package provider

import (
	"context"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const registryCredentialsPath = "/api/v1/registry-credentials"

type wireRegistryCredential struct {
	ID           string `json:"id,omitempty"`
	Name         string `json:"name"`
	RegistryHost string `json:"registry_host"`
	Username     string `json:"username"`
	Password     string `json:"password,omitempty"`
}

type registryCredentialResource struct{ resourceBase }

type registryCredentialModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	RegistryHost types.String `tfsdk:"registry_host"`
	Username     types.String `tfsdk:"username"`
	Password     types.String `tfsdk:"password"`
}

// NewRegistryCredentialResource returns the registry credential resource.
func NewRegistryCredentialResource() resource.Resource { return &registryCredentialResource{} }

func (r *registryCredentialResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_registry_credential"
}

func (r *registryCredentialResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A saved login for a container registry. The password is never read back, so drift in it cannot be detected.",
		Attributes: map[string]schema.Attribute{
			"id":            schema.StringAttribute{Computed: true, Description: "Credential ID, which is also the import ID.", PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"name":          schema.StringAttribute{Required: true, Description: "Name apps refer to."},
			"registry_host": schema.StringAttribute{Required: true, Description: "Registry host, for example ghcr.io."},
			"username":      schema.StringAttribute{Required: true, Description: "Registry user."},
			"password":      schema.StringAttribute{Required: true, Sensitive: true, Description: "Password or access token. Write only on the API, kept in state from your configuration."},
		},
	}
}

func (m registryCredentialModel) wire() wireRegistryCredential {
	return wireRegistryCredential{Name: m.Name.ValueString(), RegistryHost: m.RegistryHost.ValueString(),
		Username: m.Username.ValueString(), Password: m.Password.ValueString()}
}

// fromWire leaves the password as it is.
func (m *registryCredentialModel) fromWire(w wireRegistryCredential) {
	m.ID = types.StringValue(w.ID)
	m.Name = trimmedValue(m.Name, w.Name)
	m.RegistryHost = trimmedValue(m.RegistryHost, w.RegistryHost)
	m.Username = trimmedValue(m.Username, w.Username)
}

func (r *registryCredentialResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan registryCredentialModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out wireRegistryCredential
	if err := r.client.do(ctx, http.MethodPost, registryCredentialsPath, plan.wire(), &out); err != nil {
		resp.Diagnostics.AddError("Create registry credential failed", err.Error())
		return
	}
	plan.fromWire(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *registryCredentialResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state registryCredentialModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out wireRegistryCredential
	err := r.client.do(ctx, http.MethodGet, registryCredentialsPath+"/"+esc(state.ID.ValueString()), nil, &out)
	if isNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Read registry credential failed", err.Error())
		return
	}
	state.fromWire(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *registryCredentialResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state registryCredentialModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	item := registryCredentialsPath + "/" + esc(state.ID.ValueString())
	var out wireRegistryCredential
	err := r.client.do(ctx, http.MethodPut, item, plan.wire(), nil)
	if err == nil {
		err = r.client.do(ctx, http.MethodGet, item, nil, &out)
	}
	if err != nil {
		resp.Diagnostics.AddError("Update registry credential failed", err.Error())
		return
	}
	plan.fromWire(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *registryCredentialResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state registryCredentialModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.do(ctx, http.MethodDelete, registryCredentialsPath+"/"+esc(state.ID.ValueString()), nil, nil)
	if err != nil && !isNotFound(err) {
		resp.Diagnostics.AddError("Delete registry credential failed", err.Error())
	}
}

func (r *registryCredentialResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
