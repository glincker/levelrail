package provision

import (
	"context"
	"errors"
	"net/http"
	"strings"
)

type hostingerKeysBody struct {
	Keys []string `json:"keys"`
}

func hostingerKeyPath(id string) string { return hostingerVMs + "/" + id + "/ssh-keys" }

// AddSSHKey installs one OpenSSH public key on the machine.
func (h *Hostinger) AddSSHKey(ctx context.Context, id, publicKey string) error {
	// ref: f6b139ebc7c2
	if err := validNumericInstanceID(id); err != nil {
		return err
	}
	key := strings.TrimSpace(publicKey)
	if key == "" || strings.ContainsAny(key, "\r\n") {
		return classify(ErrInstanceInvalid, "key", errors.New("provision: public key is not valid"))
	}
	return h.do(ctx, http.MethodPost, hostingerKeyPath(id), hostingerKeysBody{Keys: []string{key}}, nil)
}

// ListSSHKeys lists the keys installed on the machine.
func (h *Hostinger) ListSSHKeys(ctx context.Context, id string) ([]SSHKey, error) {
	if err := validNumericInstanceID(id); err != nil {
		return nil, err
	}
	var docs []struct {
		Key  string `json:"key"`
		Name string `json:"name"`
	}
	if err := h.do(ctx, http.MethodGet, hostingerKeyPath(id), nil, &docs); err != nil {
		return nil, err
	}
	out := make([]SSHKey, 0, len(docs))
	for _, d := range docs {
		out = append(out, SSHKey{Name: d.Name, Key: d.Key})
	}
	return out, nil
}

// RemoveSSHKey removes one key by its exact text.
func (h *Hostinger) RemoveSSHKey(ctx context.Context, id, publicKey string) error {
	if err := validNumericInstanceID(id); err != nil {
		return err
	}
	key := strings.TrimSpace(publicKey)
	if key == "" {
		return classify(ErrInstanceInvalid, "key", errors.New("provision: public key is not valid"))
	}
	return h.do(ctx, http.MethodDelete, hostingerKeyPath(id), hostingerKeysBody{Keys: []string{key}}, nil)
}
