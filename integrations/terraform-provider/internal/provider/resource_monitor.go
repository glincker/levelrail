package provider

import (
	"context"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const monitorsPath = "/api/v1/monitors"

type wireMonitor struct {
	ID              string `json:"id,omitempty"`
	Name            string `json:"name"`
	Kind            string `json:"kind,omitempty"`
	IntervalSeconds int64  `json:"interval_seconds,omitempty"`
	TimeoutMS       int64  `json:"timeout_ms,omitempty"`
	Enabled         *bool  `json:"enabled,omitempty"`
	URL             string `json:"url,omitempty"`
	Method          string `json:"method,omitempty"`
	Contains        string `json:"contains,omitempty"`
	Host            string `json:"host,omitempty"`
	Port            int64  `json:"port,omitempty"`
	GraceSeconds    int64  `json:"grace_seconds,omitempty"`
	PingPath        string `json:"ping_path,omitempty"`
}

type monitorResource struct{ resourceBase }

type monitorModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Kind            types.String `tfsdk:"kind"`
	IntervalSeconds types.Int64  `tfsdk:"interval_seconds"`
	TimeoutMS       types.Int64  `tfsdk:"timeout_ms"`
	Enabled         types.Bool   `tfsdk:"enabled"`
	URL             types.String `tfsdk:"url"`
	Method          types.String `tfsdk:"method"`
	Contains        types.String `tfsdk:"contains"`
	Host            types.String `tfsdk:"host"`
	Port            types.Int64  `tfsdk:"port"`
	GraceSeconds    types.Int64  `tfsdk:"grace_seconds"`
	PingPath        types.String `tfsdk:"ping_path"`
}

// NewMonitorResource returns the uptime monitor resource.
func NewMonitorResource() resource.Resource { return &monitorResource{} }

func (r *monitorResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_monitor"
}

func (r *monitorResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	text := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, Computed: true, Description: desc, PlanModifiers: keep}
	}
	number := func(desc string) schema.Int64Attribute {
		return schema.Int64Attribute{Optional: true, Computed: true, Description: desc, PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}}
	}
	resp.Schema = schema.Schema{
		Description: "An uptime monitor or heartbeat.",
		Attributes: map[string]schema.Attribute{
			"id":               schema.StringAttribute{Computed: true, Description: "Monitor ID, which is also the import ID.", PlanModifiers: keep},
			"name":             schema.StringAttribute{Required: true, Description: "Label of the monitor."},
			"kind":             schema.StringAttribute{Required: true, Description: "Check kind, for example http, tcp or heartbeat.", PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"interval_seconds": number("Seconds between checks."),
			"timeout_ms":       number("Time one check may take, in milliseconds."),
			"enabled":          schema.BoolAttribute{Optional: true, Computed: true, Description: "Whether checks run.", PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}},
			"url":              text("URL of an http check."),
			"method":           text("HTTP method of an http check."),
			"contains":         text("Text an http response body must contain."),
			"host":             text("Host of a tcp check."),
			"port":             number("Port of a tcp check."),
			"grace_seconds":    number("How late a heartbeat may be."),
			"ping_path":        schema.StringAttribute{Computed: true, Sensitive: true, Description: "Heartbeat ping path with its token, returned only on create.", PlanModifiers: keep},
		},
	}
}

func (m monitorModel) wire() wireMonitor {
	w := wireMonitor{
		Name: m.Name.ValueString(), Kind: m.Kind.ValueString(), IntervalSeconds: m.IntervalSeconds.ValueInt64(),
		TimeoutMS: m.TimeoutMS.ValueInt64(), URL: m.URL.ValueString(), Method: m.Method.ValueString(),
		Contains: m.Contains.ValueString(), Host: m.Host.ValueString(), Port: m.Port.ValueInt64(), GraceSeconds: m.GraceSeconds.ValueInt64(),
	}
	if !m.Enabled.IsUnknown() {
		w.Enabled = m.Enabled.ValueBoolPointer()
	}
	return w
}

// fromWire leaves ping_path as it is: the API returns it only once.
func (m *monitorModel) fromWire(w wireMonitor) {
	m.ID, m.Name, m.Kind = types.StringValue(w.ID), types.StringValue(w.Name), types.StringValue(w.Kind)
	m.IntervalSeconds, m.TimeoutMS = types.Int64Value(w.IntervalSeconds), types.Int64Value(w.TimeoutMS)
	m.Enabled = types.BoolValue(w.Enabled == nil || *w.Enabled)
	m.URL, m.Method = types.StringValue(w.URL), types.StringValue(w.Method)
	m.Contains, m.Host = types.StringValue(w.Contains), types.StringValue(w.Host)
	m.Port, m.GraceSeconds = types.Int64Value(w.Port), types.Int64Value(w.GraceSeconds)
}

func (r *monitorResource) find(ctx context.Context, id string) (wireMonitor, bool, error) {
	var all []wireMonitor
	if err := r.client.do(ctx, http.MethodGet, monitorsPath, nil, &all); err != nil {
		return wireMonitor{}, false, err
	}
	for _, m := range all {
		if m.ID == id {
			return m, true, nil
		}
	}
	return wireMonitor{}, false, nil
}

func (r *monitorResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan monitorModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out wireMonitor
	if err := r.client.do(ctx, http.MethodPost, monitorsPath, plan.wire(), &out); err != nil {
		resp.Diagnostics.AddError("Create monitor failed", err.Error())
		return
	}
	plan.fromWire(out)
	plan.PingPath = types.StringValue(out.PingPath)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *monitorResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state monitorModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, found, err := r.find(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Read monitor failed", err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	state.fromWire(out)
	if state.PingPath.IsNull() {
		state.PingPath = types.StringValue("")
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *monitorResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state monitorModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := plan.wire()
	body.Kind = "" // the kind cannot change, a change replaces the resource
	id := state.ID.ValueString()
	err := r.client.do(ctx, http.MethodPatch, monitorsPath+"/"+esc(id), body, nil)
	var out wireMonitor
	found := false
	if err == nil {
		out, found, err = r.find(ctx, id)
	}
	if err != nil || !found {
		msg := "the monitor is gone"
		if err != nil {
			msg = err.Error()
		}
		resp.Diagnostics.AddError("Update monitor failed", msg)
		return
	}
	plan.fromWire(out)
	plan.PingPath = state.PingPath
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *monitorResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state monitorModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.do(ctx, http.MethodDelete, monitorsPath+"/"+esc(state.ID.ValueString()), nil, nil)
	if err != nil && !isNotFound(err) {
		resp.Diagnostics.AddError("Delete monitor failed", err.Error())
	}
}

func (r *monitorResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
