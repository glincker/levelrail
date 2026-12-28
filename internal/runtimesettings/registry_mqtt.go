package runtimesettings

import "time"

// MQTT publishing keys. The broker password lives in secret storage, not here.
const (
	KeyMQTTEnabled         = "mqtt.enabled"
	KeyMQTTHost            = "mqtt.host"
	KeyMQTTPort            = "mqtt.port"
	KeyMQTTTLS             = "mqtt.tls"
	KeyMQTTUsername        = "mqtt.username"
	KeyMQTTTopicPrefix     = "mqtt.topic_prefix"
	KeyMQTTDiscoveryPrefix = "mqtt.discovery_prefix"
	KeyMQTTInterval        = "mqtt.publish_interval"
	KeyMQTTTimeout         = "mqtt.timeout"
)

func init() {
	// ref: 290b61e88f5c
	add := func(d Definition) {
		d.Category, d.Apply = CategoryNetworking, ApplyLive
		Register(d)
	}
	add(Definition{Key: KeyMQTTEnabled, Kind: KindBool, Default: "false", Env: "APP_MQTT_ENABLED",
		Title: "Publish state over MQTT", Description: "Publish server, app, backup and UPS state with Home Assistant discovery."})
	add(Definition{Key: KeyMQTTHost, Kind: KindString, Default: "", Env: "APP_MQTT_HOST", CheckValue: upsWordCheck,
		Title: "MQTT broker host", Description: "Host name or IP of the broker."})
	add(Definition{Key: KeyMQTTPort, Kind: KindInt, Default: "1883", Env: "APP_MQTT_PORT", CheckValue: intRangeCheck(1, 65535),
		Title: "MQTT broker port", Description: "Usually 1883, or 8883 with TLS."})
	add(Definition{Key: KeyMQTTTLS, Kind: KindBool, Default: "false", Env: "APP_MQTT_TLS",
		Title: "MQTT over TLS", Description: "Without TLS the password crosses the network in clear text."})
	add(Definition{Key: KeyMQTTUsername, Kind: KindString, Default: "", Env: "APP_MQTT_USERNAME", CheckValue: upsWordCheck,
		Title: "MQTT user", Description: "Leave empty when the broker allows anonymous clients."})
	add(Definition{Key: KeyMQTTTopicPrefix, Kind: KindString, Default: "levelrail", Env: "APP_MQTT_TOPIC_PREFIX", CheckValue: upsWordCheck,
		Title: "MQTT topic prefix", Description: "First part of every state topic."})
	add(Definition{Key: KeyMQTTDiscoveryPrefix, Kind: KindString, Default: "homeassistant", Env: "APP_MQTT_DISCOVERY_PREFIX", CheckValue: upsWordCheck,
		Title: "Home Assistant discovery prefix", Description: "Must match the discovery prefix set in Home Assistant."})
	add(Definition{Key: KeyMQTTInterval, Kind: KindDuration, Default: "1m", Env: "APP_MQTT_PUBLISH_INTERVAL", CheckValue: durationRangeCheck(10*time.Second, time.Hour),
		Title: "MQTT publish interval", Description: "How often state is published, from 10s to 1h."})
	add(Definition{Key: KeyMQTTTimeout, Kind: KindDuration, Default: "10s", Env: "APP_MQTT_TIMEOUT", CheckValue: durationRangeCheck(time.Second, time.Minute),
		Title: "MQTT timeout", Description: "How long one publish may take, from 1s to 1m."})
}
