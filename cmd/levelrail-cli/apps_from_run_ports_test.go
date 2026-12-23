package main

import (
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestFromRunAppSendsPorts(t *testing.T) {
	published := []apiclient.PublishedPort{{ContainerPort: 9000, HostPort: 9000, Protocol: "tcp", Bind: "private"}}
	app, err := fromRunApp("web", apiclient.ImportPlan{Services: []apiclient.ImportService{
		{Image: "nginx:1.27", Port: 80, HostPort: 8123, PublishedPorts: published},
	}}, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if app.HostPort == nil || *app.HostPort != 8123 || !slices.Equal(app.PublishedPorts, published) {
		t.Fatalf("host=%v published=%v", app.HostPort, app.PublishedPorts)
	}
}
