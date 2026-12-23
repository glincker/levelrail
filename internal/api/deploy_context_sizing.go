package api

import (
	"context"
	"fmt"
	"os"
	"strconv"

	"github.com/glincker/levelrail/internal/deploycontext"
	"github.com/glincker/levelrail/internal/quota"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envPreviewMaxReplicas     = "APP_PREVIEW_MAX_REPLICAS"
	defaultPreviewMaxReplicas = 3
	sourcePreviewLimit        = "preview-limit"
)

// previewMaxReplicas is the most replicas a deploy context may ask for.
func previewMaxReplicas() int {
	// ref: d4c0562515d2
	if v, err := strconv.Atoi(os.Getenv(envPreviewMaxReplicas)); err == nil && v > 0 {
		return v
	}
	return defaultPreviewMaxReplicas
}

// applyContextSizing merges one context layer's replicas and resources, per field.
func applyContextSizing(svc *spec.Service, c deploycontext.Config) {
	if c.Replicas > 0 && svc.EffectiveWorkload() == spec.WorkloadReplicated {
		svc.Replicas = min(c.Replicas, previewMaxReplicas())
		// An explicit count and an autoscale policy are rejected together.
		svc.Autoscale = nil
	}
	if c.Memory == "" && c.CPU <= 0 {
		return
	}
	r := spec.Resources{}
	if svc.Resources != nil {
		r = *svc.Resources
	}
	if c.Memory != "" {
		// Swap is a combined cap sized for the old memory value.
		r.Memory, r.SwapMemory = c.Memory, ""
	}
	if c.CPU > 0 {
		r.CPU = c.CPU
	}
	svc.Resources = &r
}

// reclampPreview re-applies the preview ceiling after context overrides.
func reclampPreview(svc *spec.Service, policy store.PreviewAppSettings) {
	memory, cpu := previewResourceLimits(policy)
	clampPreviewResources(svc, memory, cpu)
}

// applyStoredSizing layers only the app's saved replicas and resources onto one fanned-out service.
func applyStoredSizing(svc *spec.Service, contextName, branch string, contexts map[string]deploycontext.Config) {
	for _, l := range deploycontext.Layers(contextName, branch, contexts) {
		applyContextSizing(svc, l.Config)
	}
}

func specReservation(svc spec.Service) quota.Amounts {
	if svc.Resources == nil {
		return quota.Amounts{}
	}
	n := max(svc.Replicas, spec.DefaultReplicas)
	return quota.Amounts{
		MemoryBytes: previewMemoryBytes(svc.Resources.Memory) * int64(n),
		NanoCPUs:    int64(svc.Resources.CPU*nanoCPUsPerCore) * int64(n),
	}
}

// previewSizing is one preview service before and after context sizing.
type previewSizing struct {
	name          string
	before, after spec.Service
}

// admitPreviewSizing checks what context sizing adds against the parent app's
// project and team quota. The lock is not held across the build.
func (rt *Router) admitPreviewSizing(ctx context.Context, appName string, services []previewSizing) error {
	db := rt.quotaDB()
	if db == nil {
		return nil
	}
	var delta quota.Amounts
	for _, s := range services {
		base := specReservation(s.before)
		if cur, err := rt.apps.GetDesiredService(ctx, s.name); err == nil {
			have := serviceReservation(cur.Resources, cur.Replicas)
			base.MemoryBytes = max(base.MemoryBytes, have.MemoryBytes)
			base.NanoCPUs = max(base.NanoCPUs, have.NanoCPUs)
		}
		d := growth(base, specReservation(s.after))
		delta.MemoryBytes += d.MemoryBytes
		delta.NanoCPUs += d.NanoCPUs
	}
	if delta.Unlimited() {
		return nil
	}
	owner, err := db.OwnerOfApp(ctx, appName)
	if err != nil || owner == nil {
		return err
	}
	release, denial, err := rt.admitQuota(ctx, owner.ProjectID, store.ResourceOwner{}, delta)
	if err != nil {
		return fmt.Errorf("check preview quota: %w", err)
	}
	if denial != nil {
		return fmt.Errorf("quota exceeded: %s", denial.message())
	}
	release()
	return nil
}

// capEffectiveSizing shows the values a non-production deploy really gets.
func (rt *Router) capEffectiveSizing(ctx context.Context, appName string, eff *deploycontext.Effective) {
	policy := store.DefaultPreviewAppSettings(appName)
	if rt.previewEnvironments != nil {
		policy = rt.withPreviewSizeProfile(ctx, rt.previewSettings(ctx, appName))
	}
	cpu, _ := strconv.ParseFloat(eff.CPU.Value, 64)
	svc := spec.Service{Resources: &spec.Resources{Memory: eff.Memory.Value, CPU: cpu}}
	reclampPreview(&svc, policy)
	if svc.Resources.Memory != eff.Memory.Value {
		eff.Memory = deploycontext.Setting{Value: svc.Resources.Memory, Source: sourcePreviewLimit}
	}
	if got := deploycontext.FormatCPU(svc.Resources.CPU); got != eff.CPU.Value {
		eff.CPU = deploycontext.Setting{Value: got, Source: sourcePreviewLimit}
	}
	limit := previewMaxReplicas()
	if n, err := strconv.Atoi(eff.Replicas.Value); err == nil && n > limit && eff.Replicas.Source != deploycontext.SourceApp {
		eff.Replicas = deploycontext.Setting{Value: strconv.Itoa(limit), Source: sourcePreviewLimit}
	}
}
