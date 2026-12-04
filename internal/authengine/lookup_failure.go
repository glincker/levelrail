package authengine

import (
	"context"
	"errors"

	theauth "github.com/glincker/theauth-go/v2"

	sqlitestore "github.com/glincker/theauth-go/storage/sqlite"
)

// sessionSlot collects what one lookup found, including a storage failure the library only logs.
type sessionSlot struct {
	sess *theauth.Session
	user *theauth.User
	err  error
}

func noteLookupFailure(ctx context.Context, err error) {
	if err == nil || errors.Is(err, theauth.ErrStorageNotFound) {
		return
	}
	if slot, ok := ctx.Value(sessionKey{}).(*sessionSlot); ok {
		slot.err = err
	}
}

// failureAwareStore reports session read errors, so an outage is not mistaken for signed out.
type failureAwareStore struct{ *sqlitestore.Store }

func (f failureAwareStore) SessionByTokenHash(ctx context.Context, hash []byte) (*theauth.Session, error) {
	sess, err := f.Store.SessionByTokenHash(ctx, hash)
	noteLookupFailure(ctx, err)
	return sess, err
}

func (f failureAwareStore) UserByID(ctx context.Context, id theauth.ULID) (*theauth.User, error) {
	user, err := f.Store.UserByID(ctx, id)
	noteLookupFailure(ctx, err)
	return user, err
}
