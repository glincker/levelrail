package provider

import (
	"context"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const stacksPath = "/api/v1/stacks"

// wireStackCreate is the create body. The settings are admin only, so they are sent only when set.
type wireStackCreate struct {
	Name            string `json:"name"`
	Project         string `json:"project"`
	AllowPrune      bool   `json:"allow_prune,omitempty"`
	DriftPolicy     string `json:"drift_policy,omitempty"`
	RequireApproval bool   `json:"require_approval,omitempty"`
}

// wireStackSettings is the PATCH body; nil leaves a field alone.
type wireStackSettings struct {
	AllowPrune      *bool   `json:"allow_prune,omitempty"`
	DriftPolicy     *string `json:"drift_policy,omitempty"`
	RequireApproval *bool   `json:"require_approval,omitempty"`
}

type wireStack struct {
	Name            string `json:"name"`
	Project         string `json:"project"`
	AllowPrune      bool   `json:"allow_prune"`
	DriftPolicy     string `json:"drift_policy"`
	RequireApproval bool   `json:"require_approval"`
}

type stackResource struct{ resourceBase }

type stackModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Project         types.String `tfsdk:"project"`
	AllowPrune      types.Bool   `tfsdk:"allow_prune"`
	DriftPolicy     types.String `tfsdk:"drift_policy"`
	RequireApproval types.Bool   `tfsdk:"require_approval"`
}

// NewStackResource returns the stack resource.
func NewStackResource() resource.Resource { return &stackResource{} }

func (r *stackResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	// ref: 2869a39be935
	resp.TypeName = req.ProviderTypeName + "_stack"
}

func (r *stackResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	flag := func(desc string) schema.BoolAttribute {
		return schema.BoolAttribute{Optional: true, Computed: true, Description: desc, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}}
	}
	resp.Schema = schema.Schema{
		Description: "A stack of a project that owns declared resources. Destroying it forgets the stack and leaves its resources running.",
		Attributes: map[string]schema.Attribute{
			"id":          schema.StringAttribute{Description: "Identifier assigned by the provider.", Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"name":        schema.StringAttribute{Required: true, Description: "Stack name.", PlanModifiers: replace},
			"project":     schema.StringAttribute{Required: true, Description: "Name of the project that owns the stack.", PlanModifiers: replace},
			"allow_prune": flag("Allow applies to remove resources that are no longer declared."),
			"drift_policy": schema.StringAttribute{Optional: true, Computed: true, Description: "How drift is handled: warn or lock.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"require_approval": flag("Hold applies until they are approved."),
		},
	}
}

func stackItemPath(name string) string { return stacksPath + "/" + esc(name) }

func (m *stackModel) fromWire(w wireStack) {
	m.ID = types.StringValue(w.Name)
	m.Name = types.StringValue(w.Name)
	m.Project = types.StringValue(w.Project)
	m.AllowPrune = types.BoolValue(w.AllowPrune)
	m.DriftPolicy = types.StringValue(w.DriftPolicy)
	m.RequireApproval = types.BoolValue(w.RequireApproval)
}

func (r *stackResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan stackModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := wireStackCreate{
		Name: plan.Name.ValueString(), Project: plan.Project.ValueString(),
		AllowPrune: plan.AllowPrune.ValueBool(), DriftPolicy: plan.DriftPolicy.ValueString(),
		RequireApproval: plan.RequireApproval.ValueBool(),
	}
	var out wireStack
	if err := r.client.do(ctx, http.MethodPost, stacksPath, body, &out); err != nil {
		resp.Diagnostics.AddError("Create stack failed", err.Error())
		return
	}
	plan.fromWire(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *stackResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state stackModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out wireStack
	err := r.client.do(ctx, http.MethodGet, stackItemPath(state.ID.ValueString()), nil, &out)
	if isNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Read stack failed", err.Error())
		return
	}
	state.fromWire(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update patches only what changed, since changing settings needs a root token.
func (r *stackResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state stackModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var body wireStackSettings
	if !plan.AllowPrune.Equal(state.AllowPrune) {
		body.AllowPrune = plan.AllowPrune.ValueBoolPointer()
	}
	if !plan.DriftPolicy.Equal(state.DriftPolicy) {
		body.DriftPolicy = plan.DriftPolicy.ValueStringPointer()
	}
	if !plan.RequireApproval.Equal(state.RequireApproval) {
		body.RequireApproval = plan.RequireApproval.ValueBoolPointer()
	}
	var out wireStack
	if err := r.client.do(ctx, http.MethodPatch, stackItemPath(state.ID.ValueString()), body, &out); err != nil {
		resp.Diagnostics.AddError("Update stack failed", err.Error())
		return
	}
	plan.fromWire(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete uses mode forget so a destroy never removes running apps or data.
func (r *stackResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state stackModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.do(ctx, http.MethodDelete, stackItemPath(state.ID.ValueString())+"?mode=forget", nil, nil)
	if err != nil && !isNotFound(err) {
		resp.Diagnostics.AddError("Delete stack failed", err.Error())
	}
}

func (r *stackResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
