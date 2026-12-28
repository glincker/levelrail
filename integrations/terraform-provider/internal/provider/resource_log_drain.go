package provider

import (
	"context"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type wireLogDrain struct {
	Type        string `json:"type"`
	Target      string `json:"target"`
	Enabled     bool   `json:"enabled"`
	HeaderName  string `json:"header_name,omitempty"`
	HeaderValue string `json:"header_value,omitempty"`
	Token       string `json:"token,omitempty"`
	Index       string `json:"index,omitempty"`
	Username    string `json:"username,omitempty"`
}

type logDrainResource struct{ resourceBase }

type logDrainModel struct {
	App         types.String `tfsdk:"app_name"`
	Type        types.String `tfsdk:"type"`
	Target      types.String `tfsdk:"target"`
	Enabled     types.Bool   `tfsdk:"enabled"`
	HeaderName  types.String `tfsdk:"header_name"`
	HeaderValue types.String `tfsdk:"header_value"`
	Token       types.String `tfsdk:"token"`
	Index       types.String `tfsdk:"index"`
	Username    types.String `tfsdk:"username"`
}

// NewLogDrainResource returns the per app log drain resource.
func NewLogDrainResource() resource.Resource { return &logDrainResource{} }

func (r *logDrainResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_log_drain"
}

func (r *logDrainResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	text := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, Description: desc}
	}
	secret := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, Sensitive: true, Description: desc + " Write only on the API, kept in state from your configuration."}
	}
	resp.Schema = schema.Schema{
		Description: "Forwards one app's logs to an external endpoint. The target and secrets are kept from the configuration, so drift in them is not detected.",
		Attributes: map[string]schema.Attribute{
			"app_name":     schema.StringAttribute{Required: true, Description: "App whose logs are forwarded, also the import ID.", PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"type":         schema.StringAttribute{Required: true, Description: "Drain kind, for example http, syslog, splunk or elasticsearch."},
			"target":       schema.StringAttribute{Required: true, Sensitive: true, Description: "Endpoint URL or address."},
			"enabled":      schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true), Description: "Whether logs are sent. Defaults to true."},
			"header_name":  text("Extra HTTP header name."),
			"header_value": secret("Value of the extra header."),
			"token":        secret("Splunk HEC token."),
			"index":        text("Index, for splunk."),
			"username":     text("Basic auth user, for elasticsearch."),
		},
	}
}

func logDrainPath(app string) string { return "/api/v1/apps/" + esc(app) + "/log-drain" }

func (r *logDrainResource) put(ctx context.Context, m logDrainModel) error {
	body := wireLogDrain{Type: m.Type.ValueString(), Target: m.Target.ValueString(), Enabled: m.Enabled.ValueBool(),
		HeaderName: m.HeaderName.ValueString(), HeaderValue: m.HeaderValue.ValueString(), Token: m.Token.ValueString(),
		Index: m.Index.ValueString(), Username: m.Username.ValueString()}
	return r.client.do(ctx, http.MethodPut, logDrainPath(m.App.ValueString()), body, nil)
}

func (r *logDrainResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan logDrainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.put(ctx, plan); err != nil {
		resp.Diagnostics.AddError("Set log drain failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *logDrainResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state logDrainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out wireLogDrain
	err := r.client.do(ctx, http.MethodGet, logDrainPath(state.App.ValueString()), nil, &out)
	if isNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Read log drain failed", err.Error())
		return
	}
	state.Type, state.Enabled = types.StringValue(out.Type), types.BoolValue(out.Enabled)
	// The target may come back masked, so it is only taken on import.
	if state.Target.IsNull() {
		state.Target = types.StringValue(out.Target)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *logDrainResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan logDrainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.put(ctx, plan); err != nil {
		resp.Diagnostics.AddError("Update log drain failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *logDrainResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state logDrainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.do(ctx, http.MethodDelete, logDrainPath(state.App.ValueString()), nil, nil)
	if err != nil && !isNotFound(err) {
		resp.Diagnostics.AddError("Delete log drain failed", err.Error())
	}
}

func (r *logDrainResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("app_name"), req, resp)
}
