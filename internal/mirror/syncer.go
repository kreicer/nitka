package mirror

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"nitka/internal/gitrepo"
	"nitka/internal/secret"
	"nitka/internal/store"
)

const (
	// CheckEvery is how often the connection is checked when nothing is sent.
	CheckEvery = 15 * time.Minute
	// MaxFailures in a row stop sending until a new commit or a retry by hand.
	MaxFailures = 10
	maxDelay    = time.Hour
)

// Syncer sends new commits of a space to its remote.
type Syncer struct {
	Space int64
	Repo  *gitrepo.Repo
	Store *store.Store
	Box   *secret.Box
	Git   *Git
	Log   *slog.Logger
	Now   func() time.Time

	mu sync.Mutex
}

func (s *Syncer) now() time.Time {
	if s.Now == nil {
		return time.Now()
	}
	return s.Now()
}

// Run sends and checks until ctx is done.
func (s *Syncer) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if err := s.Tick(ctx); err != nil && ctx.Err() == nil {
			s.Log.Error("git remote", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Tick pushes the head if it is new and due, or checks the connection when
// that is due. Failures of the remote are recorded, not returned.
func (s *Syncer) Tick(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := store.GetRemote(ctx, s.Store.DB(), s.Space)
	if err != nil || r == nil || r.URL == "" {
		return err
	}
	head, err := s.Repo.Head(ctx)
	if err != nil {
		return err
	}
	if head != "" && head != r.SyncedCommit && s.due(r, head) {
		return s.push(ctx, r, head)
	}
	if r.CheckedAt == nil || s.now().Sub(*r.CheckedAt) >= CheckEvery {
		return s.check(ctx, r)
	}
	return nil
}

func (s *Syncer) due(r *store.Remote, head string) bool {
	switch {
	case r.Failures == 0:
		return true
	case r.Failures >= MaxFailures:
		return head != r.FailedCommit
	}
	return r.NextAttempt == nil || !s.now().Before(*r.NextAttempt)
}

// SyncNow pushes the head at once, whatever failed before.
func (s *Syncer) SyncNow(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := store.RemoteRetry(ctx, s.Store.DB(), s.Space); err != nil {
		return err
	}
	r, err := store.GetRemote(ctx, s.Store.DB(), s.Space)
	if err != nil || r == nil || r.URL == "" {
		return err
	}
	head, err := s.Repo.Head(ctx)
	if err != nil || head == "" {
		return err
	}
	return s.push(ctx, r, head)
}

// CheckNow checks the connection at once.
func (s *Syncer) CheckNow(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := store.GetRemote(ctx, s.Store.DB(), s.Space)
	if err != nil || r == nil || r.URL == "" {
		return err
	}
	return s.check(ctx, r)
}

func (s *Syncer) push(ctx context.Context, r *store.Remote, head string) error {
	t, err := s.target(r)
	if err == nil {
		err = s.Git.Push(ctx, s.Repo, t, head)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	db := s.Store.DB()
	if err == nil {
		return store.RemoteSynced(ctx, db, s.Space, r.URL, head)
	}
	var next *time.Time
	if n := r.Failures + 1; n < MaxFailures {
		at := s.now().Add(min(time.Minute<<(n-1), maxDelay))
		next = &at
	}
	return store.RemoteFailed(ctx, db, s.Space, r.URL, head, err.Error(), next)
}

func (s *Syncer) check(ctx context.Context, r *store.Remote) error {
	t, err := s.target(r)
	if err == nil {
		err = s.Git.Check(ctx, s.Repo, t)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	return store.RemoteChecked(ctx, s.Store.DB(), s.Space, r.URL, msg)
}

var errSealed = errors.New("the saved token or key cannot be read, the key file of the wiki has changed: enter it again")

// target opens the secrets of r.
func (s *Syncer) target(r *store.Remote) (Target, error) {
	t := Target{URL: r.URL, Auth: r.Auth, Username: r.Username}
	if r.Auth == AuthHTTPS && r.Token != nil {
		tok, err := s.Box.Open(r.Token)
		if err != nil {
			return t, errSealed
		}
		t.Token = string(tok)
	}
	if r.Auth == AuthSSH && r.SSHKey != nil {
		key, err := s.Box.Open(r.SSHKey)
		if err != nil {
			return t, errSealed
		}
		t.SSHKey = key
	}
	return t, nil
}
