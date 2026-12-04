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

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/poll"
	"github.com/hpcsc/gh-pipeline/internal/schedule"
	"github.com/hpcsc/gh-pipeline/internal/store"
	"github.com/hpcsc/gh-pipeline/internal/view"
)

const (
	maxKeepRunsDays           = 36500
	unusedShareWithWebhooks   = 0.0
	unusedShareOfThePollMode  = 0.2
	unusedShareOfTheLocalMode = 0.5
	shutdownGrace             = 20 * time.Second
	gitHubCallTimeout         = shutdownGrace / 2
	healthPath                = "/health"
	healthRoute               = "GET " + healthPath
	metricsPath               = "/metrics"
	metricsRoute              = "GET " + metricsPath
	contentPolicy             = "default-src 'none'; style-src 'self' 'unsafe-inline'; font-src 'self'; frame-ancestors 'none'; base-uri 'none'"
)

var (
	ErrKeepRunsDays       = fmt.Errorf("the days to keep runs must be a whole number from 1 to %d", maxKeepRunsDays)
	ErrListenNotLoopback  = errors.New("the pages of the local mode need no sign-in, so only a loopback address, such as 127.0.0.1:8080, can answer them")
	ErrNeedsPublicAddress = errors.New("a board with a GitHub App needs its address")
)

type Config struct {
	DataFolder    string
	PublicAddress string
	Listen        string
	KeepRunsDays  int
	Log           *slog.Logger
	HTTPClient    *http.Client
	Poll          bool
	Repositories  []github.Repository
	Host          string
	ReadToken     func(ctx context.Context, host string) string
}

func (c Config) oldestRunToKeep(now time.Time) time.Time {
	return now.Add(-time.Duration(c.KeepRunsDays) * 24 * time.Hour)
}

func (c Config) withReadsRecordedBy(reads *github.Reads) Config {
	httpClient := *c.HTTPClient
	httpClient.Transport = reads.Transport(httpClient.Transport)
	c.HTTPClient = &httpClient
	return c
}

func (c Config) InLocalMode() bool {
	return c.PublicAddress == ""
}

func (c Config) CheckLocalMode() error {
	credentialsFile := newCredentialsFile(c.DataFolder)
	found, err := credentialsFile.exists()
	if err != nil {
		return err
	}
	if found {
		return fmt.Errorf("the data folder holds the credentials file %s of a GitHub App, and %w", credentialsFile.path, ErrNeedsPublicAddress)
	}
	if !c.listensOnLoopback() {
		return fmt.Errorf("the board cannot listen on %q in the local mode: %w", c.Listen, ErrListenNotLoopback)
	}
	return nil
}

func (c Config) listensOnLoopback() bool {
	host, _, err := net.SplitHostPort(c.Listen)
	return err == nil && addressHost(host).isLoopback()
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
	updates       *view.Updates
	jobs          []func(context.Context)
}

func New(config Config) (*Server, error) {
	if config.HTTPClient == nil {
		return nil, errors.New("the server needs an HTTP client for GitHub")
	}
	if config.KeepRunsDays < 1 || config.KeepRunsDays > maxKeepRunsDays {
		return nil, fmt.Errorf("%w, not %d", ErrKeepRunsDays, config.KeepRunsDays)
	}
	if config.InLocalMode() {
		return newInLocalMode(config)
	}
	return newWithGitHubApp(config)
}

func newWithGitHubApp(config Config) (*Server, error) {
	publicAddress, err := config.publicAddress()
	if err != nil {
		return nil, err
	}

	s := &Server{config: config, publicAddress: publicAddress, routes: http.NewServeMux()}
	if err := s.openStore(); err != nil {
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
	s.updates = view.NewUpdates(s.signIns)
	reads := github.NewReads(s.updates.SendToAll)
	recordingConfig := config.withReadsRecordedBy(reads)
	rateLimits := github.NewRateLimits()
	backfiller := newBackfiller(config, setup.ended, newClients(recordingConfig, setup, rateLimits, backfillCallTimeout), s.store, s.updates)
	calls := newOnDemandCalls(newClients(config, setup, rateLimits, gitHubCallTimeout))
	comparisons := newComparisons(calls)
	finder := newCommitFinder(config.Log, s.store, calls)
	s.handleViews(s.signIns, publicAddress, "github.com", setup.installAddress, backfiller, comparisons, finder, reads.Problem)
	s.routes.HandleFunc(healthRoute, newHealth(s.store, reads).answer)
	s.routes.HandleFunc("GET /setup", setup.show)
	s.routes.HandleFunc("GET /setup/{value}", setup.show)
	s.routes.HandleFunc("POST /setup/{value}", setup.sendManifest)
	s.routes.HandleFunc("GET /setup/done", setup.complete)
	unusedShare := unusedShareWithWebhooks
	if config.Poll {
		unusedShare = unusedShareOfThePollMode
	}
	loops := []*schedule.Loop{
		schedule.New(time.Hour, newDeleter(config, s.store).deleteOld),
		schedule.NewWithWaitFromWork(newConnectionChecker(config.Log, reads, newClients(recordingConfig, setup, rateLimits, gitHubCallTimeout), s.store, unusedShare).check),
	}
	if config.Poll {
		installationsClient := *config.HTTPClient
		installationsClient.Timeout = gitHubCallTimeout
		clients := newClients(recordingConfig, setup, rateLimits, gitHubCallTimeout)
		loops = append(loops,
			schedule.New(poll.InstallationsEvery, poll.NewInstallationPoller(config.Log, setup.gitHubApp, s.store, &installationsClient, backfiller.signal).Poll),
			schedule.NewWithWaitFromWork(poll.NewRepositoryPoller(config.Log, setup.ended, s.store, clients, newKeeper(config, clients, s.store, backfiller, s.updates), unusedShareOfThePollMode).Poll),
		)
	} else {
		loops = append(loops, schedule.New(redeliveryEvery, newRedeliverer(config, setup, s.store).redeliverFailed))
	}
	worker := newWorker(recordingConfig, newClients(recordingConfig, setup, rateLimits, gitHubCallTimeout), s.store, backfiller, s.updates)
	receiver := newReceiver(setup, s.store, worker, config.Log)
	s.routes.HandleFunc("POST /webhooks", receiver.receive)
	s.routes.HandleFunc(metricsRoute, newMetricsWithGitHubApp(reads, receiver, rateLimits).answer)
	s.jobs = []func(context.Context){worker.run, backfiller.run}
	for _, loop := range loops {
		s.jobs = append(s.jobs, loop.Run)
	}
	return s, nil
}

func newInLocalMode(config Config) (*Server, error) {
	if err := config.CheckLocalMode(); err != nil {
		return nil, err
	}
	if config.Host == "" {
		return nil, errors.New("the board of the local mode needs the host of its repositories")
	}
	if config.ReadToken == nil {
		return nil, errors.New("the board of the local mode needs the reader of the token that gh holds for its host")
	}

	s := &Server{config: config, routes: http.NewServeMux()}
	if err := s.openStore(); err != nil {
		return nil, err
	}
	if err := s.replaceRepositoriesOfLocalMode(); err != nil {
		_ = s.store.Close()
		return nil, err
	}

	var backfiller *backfiller
	session := github.NewSession(config.Host, config.ReadToken, func() {
		s.updates.SendToAll()
		backfiller.signal()
	})
	viewer := newLocalViewer(config.Repositories, session)
	s.updates = view.NewUpdates(viewer)
	reads := github.NewReads(s.updates.SendToAll)
	recordingConfig := config.withReadsRecordedBy(reads)
	alwaysReady := func() bool { return true }
	rateLimitStop := github.NewRateLimitStop(unusedShareOfTheLocalMode)
	backfiller = newBackfiller(config, alwaysReady, newSessionClients(recordingConfig, session, rateLimitStop, backfillCallTimeout), s.store, s.updates)
	calls := newOnDemandCalls(newSessionClients(config, session, rateLimitStop, gitHubCallTimeout))
	comparisons := newComparisons(calls)
	finder := newCommitFinder(config.Log, s.store, calls)
	s.handleViews(viewer, &url.URL{Path: "/"}, config.Host, nil, backfiller, comparisons, finder, reads.Problem)
	s.routes.HandleFunc(healthRoute, newHealth(s.store, reads).answer)
	s.routes.HandleFunc(metricsRoute, newMetricsInLocalMode(reads, rateLimitStop).answer)
	clients := newSessionClients(recordingConfig, session, rateLimitStop, gitHubCallTimeout)
	poller := poll.NewRepositoryPoller(config.Log, alwaysReady, s.store, clients, newKeeper(config, clients, s.store, backfiller, s.updates), unusedShareOfTheLocalMode)
	s.jobs = []func(context.Context){
		backfiller.run,
		schedule.New(time.Hour, newDeleter(config, s.store).deleteOld).Run,
		schedule.NewWithWaitFromWork(poller.Poll).Run,
		schedule.NewWithWaitFromWork(newConnectionChecker(config.Log, reads, newSessionClients(recordingConfig, session, rateLimitStop, gitHubCallTimeout), s.store, unusedShareOfTheLocalMode).check).Run,
	}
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
	for _, job := range s.jobs {
		background.Go(func() { job(working) })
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
	server.RegisterOnShutdown(s.updates.EndStreams)
	stopped := make(chan error, 1)
	go func() {
		<-ctx.Done()
		grace, cancel := context.WithTimeout(context.Background(), shutdownGrace)
		defer cancel()
		stopped <- server.Shutdown(grace)
	}()

	s.logListening(listener)
	if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return <-stopped
}

func (s *Server) logListening(listener net.Listener) {
	address := listener.Addr().String()
	if s.config.InLocalMode() {
		var shown []string
		for _, repository := range s.config.Repositories {
			shown = append(shown, repository.FullName())
		}
		s.config.Log.Info("the board listens", "mode", "local", "address", address, "address_to_open", "http://"+address, "repositories", strings.Join(shown, ", "), "learns_of_changes", "by polls of GitHub")
		return
	}

	learnsOfChanges := "from webhooks"
	if s.config.Poll {
		learnsOfChanges = "by polls of GitHub"
	}
	s.config.Log.Info("the board listens", "address", address, "public_address", s.publicAddress.String(), "learns_of_changes", learnsOfChanges)
}

func (s *Server) Close() error {
	return s.store.Close()
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", contentPolicy)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	switch {
	case s.config.InLocalMode():
		if !hostOfHeader(r.Host).isLoopback() {
			http.Error(w, fmt.Sprintf("The board of the local mode answers only at a loopback address, such as 127.0.0.1:8080, and not at the host %q.", r.Host), http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
	case s.needsSignIn(r):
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

func (s *Server) handleViews(viewers view.Viewers, linksFrom *url.URL, gitHubHost string, installAddress func() string, backfiller *backfiller, comparisons *comparisons, finder *commitFinder, readProblem func() (github.ReadProblem, bool)) {
	view.Handle(s.routes, view.Config{
		Log:                  s.config.Log,
		Store:                s.store,
		Viewers:              viewers,
		Updates:              s.updates,
		LinksFrom:            linksFrom,
		GitHubHost:           gitHubHost,
		ContentPolicy:        contentPolicy,
		CommitsShown:         commitsToBackfill,
		BranchSelectorPeriod: branchSelectorPeriod,
		OldestRunToKeep:      s.config.oldestRunToKeep,
		MarkBranchToBackfill: backfiller.markBranchToBackfill,
		KeepOpenedCommit:     backfiller.keepOpenedCommit,
		CommitsBehind:        comparisons.commitsBehind,
		FindCommit:           finder.find,
		InstallAddress:       installAddress,
		ReadProblem:          readProblem,
	})
}

func (s *Server) askToSignIn(w http.ResponseWriter, r *http.Request) {
	if _, pattern := s.routes.Handler(r); pattern == view.UpdatesRoute {
		s.signIns.refuse(w)
		return
	}
	s.signIns.ask(w, r)
}

func (s *Server) needsSignIn(r *http.Request) bool {
	switch {
	case r.URL.Path == "/signin" || r.URL.Path == "/signin/done" || r.URL.Path == "/webhooks" || r.URL.Path == healthPath || r.URL.Path == metricsPath || strings.HasPrefix(r.URL.Path, view.AssetsPath):
		return false
	case r.URL.Path == "/setup" || strings.HasPrefix(r.URL.Path, "/setup/"):
		_, ended := s.setup.gitHubApp()
		return ended
	default:
		return true
	}
}

func (s *Server) openStore() error {
	if err := s.prepareDataFolder(); err != nil {
		return err
	}

	opened, err := store.Open(context.Background(), s.storePath())
	if err != nil {
		return err
	}
	s.store = opened
	return nil
}

func (s *Server) replaceRepositoriesOfLocalMode() error {
	err := s.store.ReplaceRepositories(context.Background(), s.config.Repositories)
	if errors.Is(err, store.ErrHoldsInstallation) {
		return fmt.Errorf("the store %s holds an installation of a GitHub App, and %w", s.storePath(), ErrNeedsPublicAddress)
	}
	if err != nil {
		return fmt.Errorf("the board cannot start with the store %s: %w", s.storePath(), err)
	}
	return nil
}

func (s *Server) storePath() string {
	return filepath.Join(s.config.DataFolder, "board.db")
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
