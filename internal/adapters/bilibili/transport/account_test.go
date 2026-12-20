package transport

import (
	"context"
	"net/http"
	"testing"
	"time"

	"my-bilibili/internal/account"
	"my-bilibili/internal/catalog"
)

type verifiedGateway struct{}

func (verifiedGateway) Begin(context.Context) (account.Attempt, error) { return nil, account.Invalid }
func (verifiedGateway) Verify(context.Context, account.Material) error { return nil }

type retainedStore struct{ deleted func() error }

func (retainedStore) Load() (account.Material, error) { return testMaterial(), nil }
func (retainedStore) Save(account.Material) error     { return account.Storage }
func (s retainedStore) Delete() error {
	if s.deleted != nil {
		return s.deleted()
	}
	return account.Storage
}

func TestManagerPublicationAndTransportRevocationUseOneLockOrder(t *testing.T) {
	entered := make(chan struct{})
	c := testClient(t, func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: &observedBody{Reader: &waitingReader{ctx: req.Context(), entered: entered}}}, nil
	})
	var manager *account.Manager
	var scope *Scope
	store := retainedStore{deleted: func() error {
		if scope.Context().Err() == nil || manager.Snapshot().SessionEpoch != 0 {
			t.Error("native Delete began before scope revoke or under account mutex")
		}
		return account.Storage
	}}
	manager = account.NewWithPublisher(verifiedGateway{}, store, c)
	if manager.Restore() != nil {
		t.Fatal("synthetic restore failed")
	}
	eventually(t, func() bool { state := manager.Snapshot(); return state.Phase == account.SignedIn && !state.Busy })
	scope = bind(t, c)
	if scope.State().AccountEpoch != manager.Snapshot().SessionEpoch || !scope.State().Authenticated {
		t.Fatal("SignedIn preceded transport activation")
	}
	done := make(chan error, 1)
	go func() { _, err := scope.JSON(context.Background(), Detail, detailParams()); done <- err }()
	await(t, entered)
	if manager.Logout() != nil {
		t.Fatal("synthetic logout failed")
	}
	if await(t, done) != catalog.Canceled {
		t.Fatal("logout did not cancel account-bound body")
	}
	eventually(t, func() bool { state := manager.Snapshot(); return state.Phase == account.DeleteFailed && !state.Busy })
	if c.State().Authenticated || !manager.Snapshot().Stored || manager.RequestClose(false) {
		t.Fatal("delete failure hid persistence or restored authentication")
	}
	if !manager.RequestClose(true) {
		t.Fatal("explicit failed-delete acknowledgement failed")
	}
	await(t, manager.Done())
}

func TestNavExpiryFeedbackPreservesRetainedAccount(t *testing.T) {
	c := testClient(t, func(*http.Request) (*http.Response, error) { return response(`{"code":-101}`), nil })
	manager := account.NewWithPublisher(verifiedGateway{}, retainedStore{}, c)
	_ = manager.Restore()
	eventually(t, func() bool { state := manager.Snapshot(); return state.Phase == account.SignedIn && !state.Busy })
	s := bind(t, c)
	if _, err := s.JSON(context.Background(), Nav, nil); err != catalog.SessionExpired {
		t.Fatal("authenticated nav did not report expiry")
	}
	if !manager.SessionExpired(c.State().ExpiredEpoch) || manager.SessionExpired(c.State().ExpiredEpoch) {
		t.Fatal("matching expiry feedback was not one-shot")
	}
	if state := manager.Snapshot(); state.Phase != account.Expired || !state.Stored || state.SessionEpoch != 0 {
		t.Fatal("expiry lost stored account or usable epoch")
	}
	manager.RequestClose(false)
	await(t, manager.Done())
}

type profileGateway struct {
	verifiedGateway
	name string
}

func (g profileGateway) VerifyProfile(context.Context, account.Material) (account.VerifiedProfile, error) {
	return account.VerifiedProfile{Name: g.name, Face: "//i0.hdslb.com/bfs/face/" + g.name + ".jpg", MID: 42, ImageURL: "https://keys.example.test/0123456789abcdef0123456789abcdef.png", SubURL: "https://keys.example.test/fedcba9876543210fedcba9876543210.png"}, nil
}

func TestProfileFollowsActivationWithoutAnotherRequest(t *testing.T) {
	c := testClient(t, func(*http.Request) (*http.Response, error) {
		t.Error("unexpected profile request")
		return nil, account.Network
	})
	for _, name := range []string{"风铃", "晴天"} {
		m := account.NewWithPublisher(profileGateway{name: name}, retainedStore{deleted: func() error { return nil }}, c)
		if err := m.Restore(); err != nil {
			t.Fatal(err)
		}
		eventually(t, func() bool { return m.Snapshot().Phase == account.SignedIn && !m.Snapshot().Busy })
		s := bind(t, c)
		if got, face := s.DisplayProfile(); got != name || face == "" || s.VerifiedMID() != 42 || !s.keys.usable(time.Now()) {
			t.Fatal("verified profile missing")
		}
		if err := m.Logout(); err != nil {
			t.Fatal(err)
		}
		eventually(t, func() bool { return m.Snapshot().Phase == account.SignedOut && !m.Snapshot().Busy })
		for _, scope := range []*Scope{s, bind(t, c)} {
			if got, face := scope.DisplayProfile(); got != "" || face != "" || scope.VerifiedMID() != 0 || scope.keys.mixin != "" {
				t.Fatal("retired profile retained")
			}
		}
		m.RequestClose(false)
		await(t, m.Done())
	}
}
