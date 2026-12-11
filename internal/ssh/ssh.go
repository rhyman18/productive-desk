package ssh

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

var (
	ErrInvalid  = errors.New("invalid ssh host")
	ErrNotFound = errors.New("ssh host not found")

	userPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9._-]{0,31}$`)
	hostPattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$`)
)

type Host struct {
	ID   string `json:"id"`
	User string `json:"user"`
	Host string `json:"host"`
	Port int    `json:"port"`
}

type Store interface {
	Load(ctx context.Context) ([]Host, error)
	Save(ctx context.Context, hosts []Host) error
}

type Terminal interface {
	Terminal(ctx context.Context, args ...string) error
}

type Service struct {
	store Store
	term  Terminal
	log   *slog.Logger
	mu    sync.Mutex
}

func New(store Store, term Terminal, log *slog.Logger) *Service {
	return &Service{store: store, term: term, log: log}
}

func (s *Service) List(ctx context.Context) ([]Host, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.store.Load(ctx)
}

// Connect saves the host (reusing an entry with the same user, host and port) and opens it.
func (s *Service) Connect(ctx context.Context, in Host) (Host, error) {
	h, err := normalize(in)
	if err != nil {
		return Host{}, err
	}
	s.mu.Lock()
	hosts, err := s.store.Load(ctx)
	if err == nil {
		h, hosts, err = upsert(hosts, h)
	}
	if err == nil {
		err = s.store.Save(ctx, hosts)
	}
	s.mu.Unlock()
	if err != nil {
		return Host{}, err
	}
	return h, s.open(ctx, h)
}

func (s *Service) Open(ctx context.Context, id string) error {
	s.mu.Lock()
	hosts, err := s.store.Load(ctx)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(hosts, func(h Host) bool { return h.ID == id })
	if i < 0 {
		return ErrNotFound
	}
	h, err := normalize(hosts[i])
	if err != nil {
		return err
	}
	return s.open(ctx, h)
}

func (s *Service) Remove(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	hosts, err := s.store.Load(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(hosts, func(h Host) bool { return h.ID == id })
	if i < 0 {
		return ErrNotFound
	}
	if err := s.store.Save(ctx, slices.Delete(hosts, i, i+1)); err != nil {
		return err
	}
	s.log.Info("ssh shortcut removed", "id", id)
	return nil
}

// NOTE: values are validated (no leading "-") and passed after "--", so nothing a user types can
// become an ssh option such as -oProxyCommand; stored hosts are re-validated before each open.
func (s *Service) open(ctx context.Context, h Host) error {
	if err := s.term.Terminal(ctx, "/usr/bin/ssh", "-p", strconv.Itoa(h.Port), "--", h.User+"@"+h.Host); err != nil {
		return fmt.Errorf("open ssh: %w", err)
	}
	s.log.Info("ssh opened", "id", h.ID, "host", h.Host, "port", h.Port)
	return nil
}

func normalize(h Host) (Host, error) {
	h.User, h.Host = strings.TrimSpace(h.User), strings.TrimSpace(h.Host)
	if h.Port == 0 {
		h.Port = 22
	}
	if !userPattern.MatchString(h.User) || !validHost(h.Host) || h.Port < 1 || h.Port > 65535 {
		return Host{}, ErrInvalid
	}
	return h, nil
}

func validHost(h string) bool {
	return net.ParseIP(h) != nil || (len(h) <= 253 && hostPattern.MatchString(h))
}

func upsert(hosts []Host, h Host) (Host, []Host, error) {
	for _, e := range hosts {
		if e.User == h.User && strings.EqualFold(e.Host, h.Host) && e.Port == h.Port {
			return e, hosts, nil
		}
	}
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return Host{}, nil, fmt.Errorf("ssh id: %w", err)
	}
	h.ID = hex.EncodeToString(b)
	return h, append(hosts, h), nil
}

type DBStore struct{}

func (DBStore) Load(ctx context.Context) ([]Host, error) {
	rows, err := model.Query[models.SSHHost]().OrderBy("position").Get(ctx)
	if err != nil {
		return nil, fmt.Errorf("load ssh hosts: %w", err)
	}
	hosts := make([]Host, len(rows))
	for i, r := range rows {
		hosts[i] = Host{ID: r.ID, User: r.User, Host: r.Host, Port: r.Port}
	}
	return hosts, nil
}

func (DBStore) Save(ctx context.Context, hosts []Host) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := model.Query[models.SSHHost]().Delete(ctx); err != nil {
			return fmt.Errorf("clear ssh hosts: %w", err)
		}
		if len(hosts) == 0 {
			return nil
		}
		rows := make([]models.SSHHost, len(hosts))
		for i, h := range hosts {
			rows[i] = models.SSHHost{ID: h.ID, User: h.User, Host: h.Host, Port: h.Port, Position: i}
		}
		if err := model.CreateMany(ctx, rows); err != nil {
			return fmt.Errorf("save ssh hosts: %w", err)
		}
		return nil
	})
}
