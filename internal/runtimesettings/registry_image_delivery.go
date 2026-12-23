package runtimesettings

import "time"

// Keys for sending images built on the control plane to the node that runs them.
const (
	KeyImageDeliveryTimeout     = "image_delivery.timeout"
	KeyImageDeliveryMaxGB       = "image_delivery.max_gb"
	KeyImageDeliveryChunkKB     = "image_delivery.chunk_kb"
	KeyImageDeliveryConcurrency = "image_delivery.concurrency"
)

func init() {
	Register(Definition{
		Key: KeyImageDeliveryTimeout, Category: CategoryDeploys, Kind: KindDuration, Default: "30m",
		Env: "APP_IMAGE_DELIVERY_TIMEOUT", Apply: ApplyLive, CheckValue: durationRangeCheck(time.Minute, 24*time.Hour),
		Title:       "Time limit for sending a built image to a node",
		Description: "How long sending one image built on the control plane to the node that runs it may take, from 1m to 24h. Raise it for large images on a slow link.",
	})
	Register(Definition{
		Key: KeyImageDeliveryMaxGB, Category: CategoryDeploys, Kind: KindInt, Default: "20",
		Env: "APP_IMAGE_DELIVERY_MAX_GB", Apply: ApplyLive, CheckValue: intRangeCheck(1, 1024),
		Title:       "Largest built image sent to a node",
		Description: "The largest image archive in GB, from 1 to 1024, the control plane sends to a node. A larger one fails with a clear message.",
	})
	Register(Definition{
		Key: KeyImageDeliveryChunkKB, Category: CategoryDeploys, Kind: KindInt, Default: "64",
		Env: "APP_IMAGE_DELIVERY_CHUNK_KB", Apply: ApplyLive, CheckValue: intRangeCheck(16, 512),
		Title:       "Chunk size for sending a built image",
		Description: "The size in KB of one image chunk on the agent connection, from 16 to 512. Up to 64 chunks per transfer are in flight, so a larger value is faster on a distant node and uses more memory on it.",
	})
	Register(Definition{
		Key: KeyImageDeliveryConcurrency, Category: CategoryDeploys, Kind: KindInt, Default: "2",
		Env: "APP_IMAGE_DELIVERY_CONCURRENCY", Apply: ApplyLive, CheckValue: intRangeCheck(1, 32),
		Title:       "Built images sent at the same time",
		Description: "How many built images, from 1 to 32, the control plane sends to nodes at once. The others wait for a free slot.",
	})
}
