package compose

import (
	"reflect"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestToDesiredServices_SharedNamedVolumes(t *testing.T) {
	cases := []struct {
		name     string
		yaml     string
		want     map[string][]store.ServiceVolume
		wantWarn string
	}{
		{
			name: "single user keeps per-service name",
			yaml: "services:\n  a:\n    image: x\n    volumes: [\"data:/d\"]\n  b:\n    image: x\n    volumes: [\"other:/d\"]\n",
			want: map[string][]store.ServiceVolume{
				"app-a": {{Name: "app-app-a-data", ContainerPath: "/d"}},
				"app-b": {{Name: "app-app-b-other", ContainerPath: "/d"}},
			},
		},
		{
			name: "shared by writer job and readers, ro kept",
			yaml: "volumes:\n  tls:\n    x-levelrail-shared: true\n" + "services:\n  certs:\n    image: x\n    volumes: [\"tls:/tls\"]\n  k1:\n    image: x\n    volumes: [\"tls:/tls:ro\"]\n    depends_on:\n      certs:\n        condition: service_completed_successfully\n  k2:\n    image: x\n    volumes: [\"tls:/tls:ro\"]\n",
			want: map[string][]store.ServiceVolume{
				"app-certs": {{Name: "app-app-certs-tls", ContainerPath: "/tls"}},
				"app-k1":    {{Name: "app-app-certs-tls", ContainerPath: "/tls", ReadOnly: true, Owner: "app-certs"}},
				"app-k2":    {{Name: "app-app-certs-tls", ContainerPath: "/tls", ReadOnly: true, Owner: "app-certs"}},
			},
		},
		{
			name: "unmarked volume used by two services keeps per-service names",
			yaml: "volumes:\n  data:\nservices:\n  a:\n    image: x\n    volumes: [\"data:/d\"]\n  b:\n    image: x\n    volumes: [\"data:/d\"]\n",
			want: map[string][]store.ServiceVolume{
				"app-a": {{Name: "app-app-a-data", ContainerPath: "/d"}},
				"app-b": {{Name: "app-app-b-data", ContainerPath: "/d"}},
			},
		},
		{
			name: "replicated user keeps per-service volumes",
			yaml: "volumes:\n  data:\n    x-levelrail-shared: true\n" + "services:\n  a:\n    image: x\n    deploy:\n      replicas: 2\n    volumes: [\"data:/d\"]\n  b:\n    image: x\n    volumes: [\"data:/d\"]\n",
			want: map[string][]store.ServiceVolume{
				"app-a": {{Name: "app-app-a-data", ContainerPath: "/d"}},
				"app-b": {{Name: "app-app-b-data", ContainerPath: "/d"}},
			},
		},
		{
			name: "different nodes keep per-service volumes and warn",
			yaml: "volumes:\n  data:\n    x-levelrail-shared: true\n" + "services:\n  a:\n    image: x\n    x-levelrail-node: n1\n    volumes: [\"data:/d\"]\n  b:\n    image: x\n    x-levelrail-node: n2\n    volumes: [\"data:/d\"]\n",
			want: map[string][]store.ServiceVolume{
				"app-a": {{Name: "app-app-a-data", ContainerPath: "/d"}},
				"app-b": {{Name: "app-app-b-data", ContainerPath: "/d"}},
			},
			wantWarn: "different nodes",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, err := Parse([]byte(tc.yaml))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			got, warns, err := ToDesiredServices("app", f)
			if err != nil {
				t.Fatalf("ToDesiredServices: %v", err)
			}
			for _, d := range got {
				if !reflect.DeepEqual(d.Volumes, tc.want[d.Name]) {
					t.Errorf("%s volumes = %+v, want %+v", d.Name, d.Volumes, tc.want[d.Name])
				}
			}
			if tc.wantWarn != "" && !strings.Contains(strings.Join(warns, "|"), tc.wantWarn) {
				t.Errorf("warnings %v lack %q", warns, tc.wantWarn)
			}
		})
	}
}
