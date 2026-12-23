package api

import (
	"net"
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/demo"
)

const doctorIngressReachCode = "ingress_reach"

// Docker and Podman bridges, visible only from the host network namespace.
var hostBridgePrefixes = []string{"docker", "br-", "veth", "podman", "cni-"}

// doctorCheckIngressReach fails when this server runs in a bridge-network
// container, where 127.0.0.1:<published port> is not the host's loopback.
func doctorCheckIngressReach() []doctorCheckResource {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(ifaces))
	for _, i := range ifaces {
		names = append(names, i.Name)
	}
	// A Kubernetes pod routes through the cluster, not the Docker ingress.
	if os.Getenv("KUBERNETES_SERVICE_HOST") != "" {
		return nil
	}
	return ingressReachResult(demo.InContainer(), names)
}

// ingressReachResult is silent outside a container, where the question does not arise.
func ingressReachResult(inContainer bool, ifaces []string) []doctorCheckResource {
	if !inContainer {
		return nil
	}
	c := doctorCheckResource{Code: doctorIngressReachCode, Name: "Ingress to app network", Status: doctorStatusOK,
		Message: "this container shares the host network, so the ingress can reach published app ports"}
	for _, name := range ifaces {
		for _, p := range hostBridgePrefixes {
			if strings.HasPrefix(name, p) {
				return []doctorCheckResource{c}
			}
		}
	}
	c.Status = doctorStatusFail
	c.Message = "Levelrail runs in a bridge-network container: the ingress dials 127.0.0.1, which is this container and not the host, so apps are unreachable"
	c.Fix = "network_mode: host  # or docker run --network host; remove ports and set APP_HTTP_ADDR"
	c.DocsPath = "/docker#serving-apps-requires-host-networking"
	return []doctorCheckResource{c}
}
