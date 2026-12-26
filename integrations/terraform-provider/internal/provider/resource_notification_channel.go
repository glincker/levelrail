package provider

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const channelsPath = "/api/v1/notification-channels"

// wireChannelRequest is the write body; the update route replaces the whole channel.
type wireChannelRequest struct {
	Name                     string `json:"name"`
	Kind                     string `json:"kind"`
	NotifyURL                string `json:"notify_url"`
	Enabled                  bool   `json:"enabled"`
	InteractiveApprovals     bool   `json:"interactive_approvals"`
	InteractiveSecret        string `json:"interactive_secret,omitempty"`
	NotifyDeviceLogin        bool   `json:"notify_device_login"`
	NotifyDeviceLoginExpired bool   `json:"notify_device_login_expired"`
	ProjectID                string `json:"project_id,omitempty"`
	MessageTemplate          string `json:"message_template,omitempty"`
}

// wireChannel leaves out notify_url on purpose: what the API returns is never put into state.
type wireChannel struct {
	ID                       string `json:"id"`
	Name                     string `json:"name"`
	Kind                     string `json:"kind"`
	Enabled                  bool   `json:"enabled"`
	InteractiveApprovals     bool   `json:"interactive_approvals"`
	NotifyDeviceLogin        bool   `json:"notify_device_login"`
	NotifyDeviceLoginExpired bool   `json:"notify_device_login_expired"`
	ProjectID                string `json:"project_id"`
	MessageTemplate          string `json:"message_template"`
}

type notificationChannelResource struct{ resourceBase }

type notificationChannelModel struct {
	ID                       types.String `tfsdk:"id"`
	Name                     types.String `tfsdk:"name"`
	Kind                     types.String `tfsdk:"kind"`
	NotifyURL                types.String `tfsdk:"notify_url"`
	Enabled                  types.Bool   `tfsdk:"enabled"`
	InteractiveApprovals     types.Bool   `tfsdk:"interactive_approvals"`
	InteractiveSecret        types.String `tfsdk:"interactive_secret"`
	NotifyDeviceLogin        types.Bool   `tfsdk:"notify_device_login"`
	NotifyDeviceLoginExpired types.Bool   `tfsdk:"notify_device_login_expired"`
	ProjectID                types.String `tfsdk:"project_id"`
	MessageTemplate          types.String `tfsdk:"message_template"`
}

// NewNotificationChannelResource returns the notification channel resource.
func NewNotificationChannelResource() resource.Resource { return &notificationChannelResource{} }

func (r *notificationChannelResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	// ref: 3514e4601f09
	resp.TypeName = req.ProviderTypeName + "_notification_channel"
}

func (r *notificationChannelResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	flag := func(desc string, def bool) schema.BoolAttribute {
		return schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(def), Description: desc}
	}
	text := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""), Description: desc}
	}
	resp.Schema = schema.Schema{
		Description: "A destination for deploy and alert notifications. The destination and secret are never read back, so drift in them cannot be detected.",
		Attributes: map[string]schema.Attribute{
			"id":   schema.StringAttribute{Description: "Identifier assigned by the provider.", Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"name": schema.StringAttribute{Required: true, Description: "Label of the channel."},
			"kind": schema.StringAttribute{Required: true, Description: "Channel kind, for example slack, discord, generic, email or webpush."},
			"notify_url": schema.StringAttribute{Optional: true, Sensitive: true,
				Description: "Webhook URL, key or address, depending on kind. Required except for webpush. Stored in state from your configuration."},
			"enabled":                     flag("Whether the channel sends.", true),
			"interactive_approvals":       flag("Slack and Discord only: allow approving deploys from the chat.", false),
			"interactive_secret":          schema.StringAttribute{Optional: true, Sensitive: true, Description: "Slack signing secret or Discord public key. Stored in state from your configuration."},
			"notify_device_login":         flag("Send a notice when a CLI login awaits approval.", false),
			"notify_device_login_expired": flag("Send a notice when a CLI login expired unapproved.", false),
			"project_id":                  text("Limit the channel to one project. Empty means the whole instance."),
			"message_template":            text("Text that replaces the default deploy and alert messages."),
		},
	}
}

func (m notificationChannelModel) wire() wireChannelRequest {
	return wireChannelRequest{
		Name: m.Name.ValueString(), Kind: m.Kind.ValueString(), NotifyURL: m.NotifyURL.ValueString(),
		Enabled: m.Enabled.ValueBool(), InteractiveApprovals: m.InteractiveApprovals.ValueBool(),
		InteractiveSecret: m.InteractiveSecret.ValueString(), NotifyDeviceLogin: m.NotifyDeviceLogin.ValueBool(),
		NotifyDeviceLoginExpired: m.NotifyDeviceLoginExpired.ValueBool(),
		ProjectID:                m.ProjectID.ValueString(), MessageTemplate: m.MessageTemplate.ValueString(),
	}
}

// trimmedValue keeps the configured spelling when the server only trimmed whitespace.
func trimmedValue(prior types.String, got string) types.String {
	if !prior.IsNull() && !prior.IsUnknown() && strings.TrimSpace(prior.ValueString()) == got {
		return prior
	}
	return types.StringValue(got)
}

// fromWire leaves NotifyURL and InteractiveSecret as they are.
func (m *notificationChannelModel) fromWire(w wireChannel) {
	m.ID = types.StringValue(w.ID)
	m.Name = types.StringValue(w.Name)
	m.Kind = types.StringValue(w.Kind)
	m.Enabled = types.BoolValue(w.Enabled)
	m.InteractiveApprovals = types.BoolValue(w.InteractiveApprovals)
	m.NotifyDeviceLogin = types.BoolValue(w.NotifyDeviceLogin)
	m.NotifyDeviceLoginExpired = types.BoolValue(w.NotifyDeviceLoginExpired)
	m.ProjectID = trimmedValue(m.ProjectID, w.ProjectID)
	m.MessageTemplate = trimmedValue(m.MessageTemplate, w.MessageTemplate)
}

func (r *notificationChannelResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan notificationChannelModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out wireChannel
	if err := r.client.do(ctx, http.MethodPost, channelsPath, plan.wire(), &out); err != nil {
		resp.Diagnostics.AddError("Create notification channel failed", err.Error())
		return
	}
	plan.fromWire(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read lists channels because the API has no single-item GET.
func (r *notificationChannelResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state notificationChannelModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var all []wireChannel
	if err := r.client.do(ctx, http.MethodGet, channelsPath, nil, &all); err != nil {
		resp.Diagnostics.AddError("Read notification channel failed", err.Error())
		return
	}
	i := slices.IndexFunc(all, func(c wireChannel) bool { return c.ID == state.ID.ValueString() })
	if i < 0 {
		resp.State.RemoveResource(ctx)
		return
	}
	state.fromWire(all[i])
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *notificationChannelResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state notificationChannelModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out wireChannel
	if err := r.client.do(ctx, http.MethodPut, channelsPath+"/"+esc(state.ID.ValueString()), plan.wire(), &out); err != nil {
		resp.Diagnostics.AddError("Update notification channel failed", err.Error())
		return
	}
	plan.fromWire(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *notificationChannelResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state notificationChannelModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.do(ctx, http.MethodDelete, channelsPath+"/"+esc(state.ID.ValueString()), nil, nil)
	if err != nil && !isNotFound(err) {
		resp.Diagnostics.AddError("Delete notification channel failed", err.Error())
	}
}

func (r *notificationChannelResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
