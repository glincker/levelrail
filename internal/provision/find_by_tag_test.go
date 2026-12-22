package provision

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFindServerByTag(t *testing.T) {
	cases := []struct {
		name, body, want string
		find             func(url string) (string, error)
	}{
		{"digitalocean", `{"droplets":[{"id":7,"tags":["levelrail-provision-p1"]}]}`, "7", findDO},
		{"digitalocean none", `{"droplets":[]}`, "", findDO},
		{"vultr", `{"instances":[{"id":"x","tags":["other"]},{"id":"y","tags":["levelrail-provision-p1"]}]}`, "y", findVultr},
		{"vultr none", `{"instances":[]}`, "", findVultr},
		{"linode", `{"data":[{"id":9,"tags":["lr-prov-p1"]}]}`, "9", findLinode},
		{"linode none", `{"data":[]}`, "", findLinode},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(c.body))
			}))
			defer srv.Close()
			got, err := c.find(srv.URL)
			if err != nil || got != c.want {
				t.Fatalf("got %q, %v; want %q", got, err, c.want)
			}
		})
	}
}

// A filtered search that returns rows without the tag is not a "no such server" answer.
func TestFindServerByTagRejectsUnmatchedRows(t *testing.T) {
	cases := []struct {
		name, body string
		find       func(url string) (string, error)
	}{
		{"digitalocean", `{"droplets":[{"id":7,"tags":["other"]}]}`, findDO},
		{"digitalocean without tags", `{"droplets":[{"id":7}]}`, findDO},
		{"linode", `{"data":[{"id":9,"tags":["other"]}]}`, findLinode},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(c.body))
			}))
			defer srv.Close()
			if got, err := c.find(srv.URL); err == nil || got != "" {
				t.Fatalf("got %q, %v; want an error", got, err)
			}
		})
	}
}

func findDO(url string) (string, error) {
	d := NewDigitalOcean("t")
	d.client.base = url
	return d.FindServerByTag(context.Background(), "", "p1")
}

func findVultr(url string) (string, error) {
	v := NewVultr("t")
	v.client.base = url
	return v.FindServerByTag(context.Background(), "", "p1")
}

func findLinode(url string) (string, error) {
	l := NewLinode("t")
	l.client.base = url
	return l.FindServerByTag(context.Background(), "", "p1")
}
