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

const backupTargetsPath = "/api/v1/backup-targets"

// wireBackupTargetRequest is the write body. The credential fields are write only on the API.
type wireBackupTargetRequest struct {
	Name                 string `json:"name"`
	Provider             string `json:"provider"`
	Endpoint             string `json:"endpoint,omitempty"`
	Region               string `json:"region,omitempty"`
	Bucket               string `json:"bucket"`
	AccessKeyID          string `json:"access_key_id,omitempty"`
	SecretAccessKey      string `json:"secret_access_key,omitempty"`
	PrivateKey           string `json:"private_key,omitempty"`
	PrivateKeyPassphrase string `json:"private_key_passphrase,omitempty"`
	HostKey              string `json:"host_key,omitempty"`
	ShareID              string `json:"share_id,omitempty"`
	CABundle             string `json:"ca_bundle,omitempty"`
	ClearCABundle        bool   `json:"clear_ca_bundle,omitempty"`
	// EncryptDumps and IncrementalVolumes are create only; updates use their own routes.
	EncryptDumps       *bool `json:"encrypt_dumps,omitempty"`
	IncrementalVolumes bool  `json:"incremental_volumes,omitempty"`
}

type wireBackupTarget struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	Provider           string `json:"provider"`
	Endpoint           string `json:"endpoint"`
	Region             string `json:"region"`
	Bucket             string `json:"bucket"`
	HostKey            string `json:"host_key"`
	ShareID            string `json:"share_id"`
	EncryptDumps       bool   `json:"encrypt_dumps"`
	IncrementalVolumes bool   `json:"incremental_volumes"`
}

type backupTargetResource struct{ resourceBase }

type backupTargetModel struct {
	ID                   types.String `tfsdk:"id"`
	Name                 types.String `tfsdk:"name"`
	Provider             types.String `tfsdk:"provider_kind"`
	Endpoint             types.String `tfsdk:"endpoint"`
	Region               types.String `tfsdk:"region"`
	Bucket               types.String `tfsdk:"bucket"`
	AccessKeyID          types.String `tfsdk:"access_key_id"`
	SecretAccessKey      types.String `tfsdk:"secret_access_key"`
	PrivateKey           types.String `tfsdk:"private_key"`
	PrivateKeyPassphrase types.String `tfsdk:"private_key_passphrase"`
	CABundle             types.String `tfsdk:"ca_bundle"`
	HostKey              types.String `tfsdk:"host_key"`
	ShareID              types.String `tfsdk:"share_id"`
	EncryptDumps         types.Bool   `tfsdk:"encrypt_dumps"`
	IncrementalVolumes   types.Bool   `tfsdk:"incremental_volumes"`
}

// NewBackupTargetResource returns the backup target resource.
func NewBackupTargetResource() resource.Resource { return &backupTargetResource{} }

func (r *backupTargetResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	// ref: 1bd4736c0392
	resp.TypeName = req.ProviderTypeName + "_backup_target"
}

func (r *backupTargetResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	text := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, Computed: true, Description: desc}
	}
	secret := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, Sensitive: true, Description: desc + " Write only on the API, kept in state from your configuration."}
	}
	flag := func(desc string) schema.BoolAttribute {
		return schema.BoolAttribute{Optional: true, Computed: true, Description: desc, PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}}
	}
	resp.Schema = schema.Schema{
		Description: "A place backups are written to. Credentials are never read back, so drift in them cannot be detected.",
		Attributes: map[string]schema.Attribute{
			"id":   schema.StringAttribute{Description: "Identifier assigned by the provider.", Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"name": schema.StringAttribute{Required: true, Description: "Label of the target."},
			// "provider" is a reserved attribute name in Terraform.
			"provider_kind":          schema.StringAttribute{Required: true, Description: "Storage kind, for example aws, custom, sftp, webdav, azure, local or share."},
			"bucket":                 schema.StringAttribute{Required: true, Description: "Bucket, container or directory, depending on the kind."},
			"endpoint":               text("Endpoint URL or host for kinds that need one."),
			"region":                 text("Region, for kinds that use one."),
			"host_key":               text("Pinned SSH host key of an sftp target."),
			"share_id":               text("ID of a registered network share, for kind share."),
			"access_key_id":          secret("Access key ID, or the user name for sftp."),
			"secret_access_key":      secret("Secret access key, or the password."),
			"private_key":            secret("SFTP private key."),
			"private_key_passphrase": secret("Passphrase of the SFTP private key."),
			"ca_bundle":              secret("PEM bundle for webdav targets."),
			"encrypt_dumps":          flag("Encrypt new database dumps."),
			"incremental_volumes":    flag("Back up volumes incrementally and encrypted."),
		},
	}
}

func (m backupTargetModel) wire() wireBackupTargetRequest {
	return wireBackupTargetRequest{
		Name: m.Name.ValueString(), Provider: m.Provider.ValueString(), Bucket: m.Bucket.ValueString(),
		Endpoint: m.Endpoint.ValueString(), Region: m.Region.ValueString(),
		AccessKeyID: m.AccessKeyID.ValueString(), SecretAccessKey: m.SecretAccessKey.ValueString(),
		PrivateKey: m.PrivateKey.ValueString(), PrivateKeyPassphrase: m.PrivateKeyPassphrase.ValueString(),
		HostKey: m.HostKey.ValueString(), ShareID: m.ShareID.ValueString(), CABundle: m.CABundle.ValueString(),
	}
}

// fromWire leaves the credential fields as they are.
func (m *backupTargetModel) fromWire(w wireBackupTarget) {
	m.ID = types.StringValue(w.ID)
	m.Name = types.StringValue(w.Name)
	m.Provider = types.StringValue(w.Provider)
	m.Bucket = trimmedValue(m.Bucket, w.Bucket)
	m.Endpoint = trimmedValue(m.Endpoint, w.Endpoint)
	m.Region = trimmedValue(m.Region, w.Region)
	m.HostKey = trimmedValue(m.HostKey, w.HostKey)
	m.ShareID = trimmedValue(m.ShareID, w.ShareID)
	m.EncryptDumps = types.BoolValue(w.EncryptDumps)
	m.IncrementalVolumes = types.BoolValue(w.IncrementalVolumes)
}

func (r *backupTargetResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan backupTargetModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := plan.wire()
	if !plan.EncryptDumps.IsUnknown() {
		body.EncryptDumps = plan.EncryptDumps.ValueBoolPointer()
	}
	body.IncrementalVolumes = plan.IncrementalVolumes.ValueBool()
	var out wireBackupTarget
	if err := r.client.do(ctx, http.MethodPost, backupTargetsPath, body, &out); err != nil {
		resp.Diagnostics.AddError("Create backup target failed", err.Error())
		return
	}
	plan.fromWire(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *backupTargetResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state backupTargetModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var out wireBackupTarget
	err := r.client.do(ctx, http.MethodGet, backupTargetsPath+"/"+esc(state.ID.ValueString()), nil, &out)
	if isNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Read backup target failed", err.Error())
		return
	}
	state.fromWire(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// setFlag flips one of the settings that the update route does not accept.
func (r *backupTargetResource) setFlag(ctx context.Context, id, route string, plan, state types.Bool) error {
	if plan.IsUnknown() || plan.Equal(state) {
		return nil
	}
	return r.client.do(ctx, http.MethodPut, backupTargetsPath+"/"+esc(id)+"/"+route, map[string]bool{"enabled": plan.ValueBool()}, nil)
}

func (r *backupTargetResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state backupTargetModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	item := backupTargetsPath + "/" + esc(id)
	body := plan.wire()
	body.ClearCABundle = plan.CABundle.IsNull() && !state.CABundle.IsNull()
	err := r.client.do(ctx, http.MethodPut, item, body, nil)
	if err == nil {
		err = r.setFlag(ctx, id, "encryption", plan.EncryptDumps, state.EncryptDumps)
	}
	if err == nil {
		err = r.setFlag(ctx, id, "incremental-volumes", plan.IncrementalVolumes, state.IncrementalVolumes)
	}
	var out wireBackupTarget
	if err == nil {
		err = r.client.do(ctx, http.MethodGet, item, nil, &out)
	}
	if err != nil {
		resp.Diagnostics.AddError("Update backup target failed", err.Error())
		return
	}
	plan.fromWire(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Delete reports the API refusal when schedules or other targets still use it.
func (r *backupTargetResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state backupTargetModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.do(ctx, http.MethodDelete, backupTargetsPath+"/"+esc(state.ID.ValueString()), nil, nil)
	if err != nil && !isNotFound(err) {
		resp.Diagnostics.AddError("Delete backup target failed", err.Error())
	}
}

func (r *backupTargetResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
