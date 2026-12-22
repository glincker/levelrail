package core

import (
	"context"
	"errors"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/coreapi/corev1"
	"github.com/glincker/levelrail/coreapi/wire"
)

// maxLinkID bounds the ids the link role may send before any lookup happens.
const maxLinkID = 128

type attachStream = grpc.BidiStreamingClient[corev1.LinkHostReply, corev1.LinkHostRequest]

// linkAttach answers the link role's requests on one Attach stream. It checks shape, order and
// size; the host checks whether the link may do it.
type linkAttach struct {
	cfg    LinkConfig
	host   api.LinkHost
	stream attachStream
	sendMu sync.Mutex
	wg     sync.WaitGroup
}

// openAttach starts the stream and waits for the role's ready message.
func openAttach(ctx context.Context, cfg LinkConfig, cc grpc.ClientConnInterface, host api.LinkHost) (*linkAttach, error) {
	// ref: c5bd1a983e31
	st, err := corev1.NewLinkServiceClient(cc).Attach(ctx)
	if err != nil {
		return nil, wire.LinkErrorFromStatus(err)
	}
	first := make(chan error, 1)
	go func() {
		m, err := st.Recv()
		if err == nil && (m.GetReady() == nil || m.GetRequestId() != 0) {
			err = errors.New("link role did not announce itself")
		}
		first <- err
	}()
	select {
	case err = <-first:
	case <-time.After(cfg.Engine.StartTimeout):
		err = errors.New("link role did not attach in time")
	case <-ctx.Done():
		err = ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	return &linkAttach{cfg: cfg, host: host, stream: st}, nil
}

// serve runs until the stream ends, then waits for running host calls.
func (a *linkAttach) serve(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer a.wg.Wait()
	defer cancel()
	slots := make(chan struct{}, a.cfg.MaxInflight)
	var last uint64
	for {
		req, err := a.stream.Recv()
		if err != nil {
			return err
		}
		id := req.GetRequestId()
		if id <= last {
			// A repeated id must never run twice, whatever it asks for.
			if err := a.reply(id, &corev1.LinkHostReply{}, &api.LinkError{Code: api.LinkCodeDuplicate}); err != nil {
				return err
			}
			continue
		}
		last = id
		select {
		case slots <- struct{}{}:
		default:
			if err := a.reply(id, &corev1.LinkHostReply{}, &api.LinkError{Code: api.LinkCodeBusy}); err != nil {
				return err
			}
			continue
		}
		a.wg.Go(func() {
			defer func() { <-slots }()
			cctx, done := context.WithTimeout(ctx, a.cfg.CallTimeout)
			defer done()
			rep, err := a.handle(cctx, req)
			// A failed send also ends Recv, which stops serve.
			_ = a.reply(id, rep, err)
		})
	}
}

func (a *linkAttach) handle(ctx context.Context, req *corev1.LinkHostRequest) (*corev1.LinkHostReply, error) {
	link := req.GetLinkId()
	rep := &corev1.LinkHostReply{}
	if link == "" || len(link) > maxLinkID {
		return rep, &api.LinkError{Code: api.LinkCodeInvalid}
	}
	switch b := req.GetBody().(type) {
	case *corev1.LinkHostRequest_SaveState:
		state, expected := b.SaveState.GetState(), b.SaveState.GetExpectedVersion()
		if len(state) == 0 || expected < 0 {
			return rep, &api.LinkError{Code: api.LinkCodeInvalid}
		}
		if len(state) > a.cfg.StateMaxBytes {
			return rep, &api.LinkError{Code: api.LinkCodeTooLarge}
		}
		v, err := a.host.SaveState(ctx, link, state, expected)
		rep.Body = &corev1.LinkHostReply_StateSaved{StateSaved: &corev1.LinkStateSaved{Version: v}}
		return rep, err
	case *corev1.LinkHostRequest_ReadStatus:
		st, err := a.host.ReadStatus(ctx, link)
		rep.Body = &corev1.LinkHostReply_Status{Status: wire.ToLinkStatus(st)}
		return rep, err
	case *corev1.LinkHostRequest_RequestDeploy:
		d := wire.FromLinkDeploy(b.RequestDeploy)
		// Two different link ids in one message would let a grant check and the deploy disagree.
		if d.LinkID != link {
			return rep, &api.LinkError{Code: api.LinkCodeInvalid}
		}
		if err := checkLinkDeploy(d, time.Now()); err != nil {
			return rep, err
		}
		r, err := a.host.RequestDeploy(ctx, d)
		rep.Body = &corev1.LinkHostReply_Deploy{Deploy: wire.ToLinkDeployResult(r)}
		return rep, err
	case *corev1.LinkHostRequest_ReportEvent:
		rep.Body = &corev1.LinkHostReply_EventAccepted{EventAccepted: &corev1.LinkEventAccepted{}}
		return rep, a.host.ReportEvent(ctx, link, wire.FromLinkEvent(b.ReportEvent))
	default:
		return rep, &api.LinkError{Code: api.LinkCodeInvalid}
	}
}

// reply sends one answer; an error or an oversized body goes out without the body.
func (a *linkAttach) reply(id uint64, rep *corev1.LinkHostReply, err error) error {
	rep.RequestId = id
	if err == nil && proto.Size(rep) > a.cfg.Engine.MaxMsgBytes {
		err = &api.LinkError{Code: api.LinkCodeTooLarge}
	}
	if err != nil {
		rep.Body, rep.Error = nil, wire.ToLinkError(err)
	}
	a.sendMu.Lock()
	defer a.sendMu.Unlock()
	return a.stream.Send(rep)
}
