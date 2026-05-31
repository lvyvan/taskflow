package cli

// This file provides thin wrappers around the store/scheduler/server packages
// so that daemon_cmd.go can start the daemon foreground without importing
// those packages directly (avoiding import cycles and keeping the bridge clean).

import (
	"taskflow/internal/config"
	"taskflow/internal/scheduler"
	"taskflow/internal/server"
	"taskflow/internal/store"
)

func newDaemonStore() (*store.Store, error) {
	return store.NewStore()
}

func closeDaemonStore(s *store.Store) error {
	return s.Close()
}

func newDaemonScheduler(st *store.Store, cfg *config.Config) *scheduler.Scheduler {
	return scheduler.NewScheduler(st, cfg)
}

func startDaemonScheduler(sc *scheduler.Scheduler) {
	sc.Start()
}

func stopDaemonScheduler(sc *scheduler.Scheduler) {
	sc.Stop()
}

func newDaemonServer(st *store.Store, cfg *config.Config, sc *scheduler.Scheduler) *server.Server {
	return server.NewServer(st, cfg, sc)
}

func startDaemonServer(s *server.Server) error {
	return s.Start()
}

func stopDaemonServer(s *server.Server) {
	s.Stop()
}

func waitDaemonQuit(s *server.Server) {
	<-s.QuitChan()
}
