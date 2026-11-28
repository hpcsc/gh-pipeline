package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/poll"
	"github.com/hpcsc/gh-pipeline/internal/schedule"
	"github.com/hpcsc/gh-pipeline/internal/store"
)

const (
	maxKeepRunsDays   = 36500
	shutdownGrace     = 20 * time.Second
	gitHubCallTimeout = shutdownGrace / 2
	contentPolicy     = "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'"
	updatesRoute      = "GET /repositories/{owner}/{name}/updates"
)

var ErrKeepRunsDays = fmt.Errorf("the days to keep runs must be a whole number from 1 to %d", maxKeepRunsDays)

type Config struct {
	DataFolder    string
	PublicAddress string
	Listen        string
	KeepRunsDays  int
	Log           *slog.Logger
	HTTPClient    *http.Client
	Poll          bool
}

func (c Config) oldestRunToKeep(now time.Time) time.Time {
	return now.Add(-time.Duration(c.KeepRunsDays) * 24 * time.Hour)
}

func (c Config) publicAddress() (*url.URL, error) {
	address, err := url.Parse(c.PublicAddress)
	if err != nil ||
		address.Scheme != "https" ||
		address.Hostname() == "" ||
		address.User != nil ||
		(address.Path != "" && address.Path != "/") ||
		address.RawQuery != "" || address.ForceQuery ||
		address.Fragment != "" {
		return nil, fmt.Errorf("the public address %q must be an https address with a host and no path, query or fragment, for example https://board.example.com", c.PublicAddress)
	}

	return &url.URL{Scheme: "https", Host: address.Host}, nil
}

type Server struct {
	config        Config
	publicAddress *url.URL
	routes        *http.ServeMux
	setup         *setup
	signIns       *signIns
	store         *store.Store
	updates       *updates
	worker        *worker
	backfiller    *backfiller
	loops         []*schedule.Loop
}

func New(config Config) (*Server, error) {
	if config.HTTPClient == nil {
		return nil, errors.New("the server needs an HTTP client for GitHub")
	}
	if config.KeepRunsDays < 1 || config.KeepRunsDays > maxKeepRunsDays {
		return nil, fmt.Errorf("%w, not %d", ErrKeepRunsDays, config.KeepRunsDays)
	}

	publicAddress, err := config.publicAddress()
	if err != nil {
		return nil, err
	}

	s := &Server{config: config, publicAddress: publicAddress, routes: http.NewServeMux()}
	if err := s.prepareDataFolder(); err != nil {
		return nil, err
	}

	s.store, err = store.Open(context.Background(), filepath.Join(config.DataFolder, "board.db"))
	if err != nil {
		return nil, err
	}

	setup, err := newSetup(config, publicAddress)
	if err != nil {
		_ = s.store.Close()
		return nil, err
	}
	s.setup = setup

	s.signIns = newSignIns(config, publicAddress, setup)
	s.routes.HandleFunc("GET /signin", s.signIns.sendToGitHub)
	s.routes.HandleFunc("GET /signin/done", s.signIns.complete)
	s.routes.HandleFunc("POST /signout", s.signIns.signOut)
	scripts := newScripts()
	s.routes.HandleFunc("GET /scripts/", scripts.serve)
	s.updates = newUpdates(s.signIns)
	commitsView := newCommitsView(config, publicAddress, s.signIns, s.store, scripts)
	s.routes.HandleFunc("GET /{$}", newRepositoriesView(setup, s.signIns, commitsView).show)
	s.routes.HandleFunc("GET /repositories/{owner}/{name}", commitsView.show)
	s.routes.HandleFunc("GET /repositories/{owner}/{name}/commits/{sha}", commitsView.show)
	s.routes.HandleFunc(updatesRoute, s.updates.serve)
	s.routes.HandleFunc("GET /setup", setup.show)
	s.routes.HandleFunc("GET /setup/{value}", setup.show)
	s.routes.HandleFunc("POST /setup/{value}", setup.sendManifest)
	s.routes.HandleFunc("GET /setup/done", setup.complete)
	s.backfiller = newBackfiller(config, setup, s.store)
	s.loops = []*schedule.Loop{schedule.New(time.Hour, newDeleter(config, s.store).deleteOld)}
	if config.Poll {
		installationsClient := *config.HTTPClient
		installationsClient.Timeout = gitHubCallTimeout
		clients := newClients(config, setup)
		s.loops = append(s.loops,
			schedule.New(poll.InstallationsEvery, poll.NewInstallationPoller(config.Log, setup.gitHubApp, s.store, &installationsClient, s.backfiller.signal).Poll),
			schedule.NewWithWaitFromWork(poll.NewRepositoryPoller(config.Log, setup.gitHubApp, s.store, clients, newKeeper(config, clients, s.store, s.backfiller, s.updates)).Poll),
		)
	} else {
		s.loops = append(s.loops, schedule.New(redeliveryEvery, newRedeliverer(config, setup, s.store).redeliverFailed))
	}
	s.worker = newWorker(config, setup, s.store, s.backfiller, s.updates)
	s.routes.HandleFunc("POST /webhooks", newReceiver(setup, s.store, s.worker, config.Log).receive)
	return s, nil
}

func (s *Server) Run(ctx context.Context) error {
	listener, err := net.Listen("tcp", s.config.Listen)
	if err != nil {
		return fmt.Errorf("the server cannot listen on %s: %w", s.config.Listen, err)
	}
	return s.Serve(ctx, listener)
}

func (s *Server) Serve(ctx context.Context, listener net.Listener) error {
	working, stopWorking := context.WithCancel(ctx)
	var background sync.WaitGroup
	background.Go(func() { s.worker.run(working) })
	background.Go(func() { s.backfiller.run(working) })
	for _, loop := range s.loops {
		background.Go(func() { loop.Run(working) })
	}
	defer func() {
		stopWorking()
		background.Wait()
	}()

	server := &http.Server{
		Handler:           s,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	server.RegisterOnShutdown(s.updates.endStreams)
	stopped := make(chan error, 1)
	go func() {
		<-ctx.Done()
		grace, cancel := context.WithTimeout(context.Background(), shutdownGrace)
		defer cancel()
		stopped <- server.Shutdown(grace)
	}()

	learnsOfChanges := "from webhooks"
	if s.config.Poll {
		learnsOfChanges = "by polls of GitHub"
	}
	s.config.Log.Info("the board listens", "address", listener.Addr().String(), "public_address", s.publicAddress.String(), "learns_of_changes", learnsOfChanges)
	if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return <-stopped
}

func (s *Server) Close() error {
	return s.store.Close()
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", contentPolicy)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if s.needsSignIn(r) {
		signedIn, found := s.signIns.attach(r)
		if !found {
			s.askToSignIn(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		r = signedIn
	}
	s.routes.ServeHTTP(w, r)
}

func (s *Server) askToSignIn(w http.ResponseWriter, r *http.Request) {
	if _, pattern := s.routes.Handler(r); pattern == updatesRoute {
		s.signIns.refuse(w)
		return
	}
	s.signIns.ask(w, r)
}

func (s *Server) needsSignIn(r *http.Request) bool {
	switch {
	case r.URL.Path == "/signin" || r.URL.Path == "/signin/done" || r.URL.Path == "/webhooks" || strings.HasPrefix(r.URL.Path, "/scripts/"):
		return false
	case r.URL.Path == "/setup" || strings.HasPrefix(r.URL.Path, "/setup/"):
		_, ended := s.setup.gitHubApp()
		return ended
	default:
		return true
	}
}

func (s *Server) prepareDataFolder() error {
	if err := os.MkdirAll(s.config.DataFolder, 0o700); err != nil {
		return fmt.Errorf("the server cannot create the data folder %s: %w", s.config.DataFolder, err)
	}

	probe, err := os.CreateTemp(s.config.DataFolder, ".write-check-")
	if err != nil {
		return fmt.Errorf("the server cannot write to the data folder %s: %w", s.config.DataFolder, err)
	}
	_ = probe.Close()
	return os.Remove(probe.Name())
}
