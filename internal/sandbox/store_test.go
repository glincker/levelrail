package sandbox

import (
	"context"
	"slices"
)

type memStore struct{ rows []Account }

func newMemStore() *memStore { return &memStore{} }

func (m *memStore) CreateSandboxAccount(_ context.Context, a Account) error {
	m.rows = append(m.rows, a)
	return nil
}

func (m *memStore) ListSandboxAccounts(context.Context) ([]Account, error) {
	return m.rows, nil
}

func (m *memStore) GetSandboxAccount(_ context.Context, id string) (*Account, error) {
	for _, a := range m.rows {
		if a.ID == id {
			return &a, nil
		}
	}
	return nil, ErrAccountNotFound
}

func (m *memStore) DeleteSandboxAccount(_ context.Context, id string) error {
	m.rows = slices.DeleteFunc(m.rows, func(a Account) bool { return a.ID == id })
	return nil
}
