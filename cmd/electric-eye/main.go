// SPDX-FileCopyrightText: 2021 Eric R. Rath
// SPDX-License-Identifier: MPL-2.0

// Package main provides the entrypoint for the application, and all the
// high-level organization.
//
// The application performs two essential operations.  First, it polls a
// collection of monitors for "up" status, response time, and TLS certificate
// validity.  Second, it publishes a set of Prometheus metrics describing those
// polling results (so that a Prometheus instance can scrape those metrics and
// fire alerts when monitors go down or need new TLS certs).
//
// The two operations are performed by different sets of goroutines, and
// channels are used to coordinate work by those goroutines.  To make it easier
// to understand how the channels and goroutines work together, all channels and
// goroutines are created and "wired together" in this package.
package main

import (
	"flag"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/ericrrath/electric-eye/internal/poll"
	"github.com/ericrrath/electric-eye/internal/publish"
	"github.com/ericrrath/electric-eye/internal/util"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	_ "golang.org/x/crypto/x509roots/fallback"
)

func main() {
	monitorsPath := flag.String("monitorsPath", "", "path to monitors file, e.g. /tmp/monitors.json")
	pollPeriod := flag.Duration("pollPeriod", 1*time.Minute, "duration between polls, default '1m'")
	pollTimeout := flag.Duration("pollTimeout", 30*time.Second, "request timeout when polling, default '30s'")
	listenAddress := flag.String("listenAddress", ":8080", "address to listen on for HTTP metrics requests, default ':8080'")
	numPollers := flag.Int("numPollers", 10, "number of concurrent pollers, default 10")
	env := flag.String("env", "", "'env' label added to each metric; allows aggregation of metrics from multiple electric-eye instances")

	var logLevel slog.Level
	flag.TextVar(&logLevel, "logLevel", slog.LevelInfo, "log level (debug, info, warn, error), default 'info'")
	flag.Parse()

	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: logLevel})))

	if len(*monitorsPath) == 0 {
		slog.Error("monitorsPath is required")
		os.Exit(1)
	}
	if *numPollers < 1 {
		slog.Error("invalid numPollers; must be >= 1", "numPollers", *numPollers)
		os.Exit(1)
	}
	if *pollPeriod <= 0 {
		slog.Error("invalid pollPeriod; must be > 0", "pollPeriod", *pollPeriod)
		os.Exit(1)
	}
	if *pollTimeout <= 0 {
		slog.Error("invalid pollTimeout; must be > 0", "pollTimeout", *pollTimeout)
		os.Exit(1)
	}

	// Ensure the limit on open file descriptors for this process is twice the number of pollers.  I'll probably need
	// to adjust this further as I get a better understanding of how many network connections are used.
	limit := uint64(2 * *numPollers)
	if err := util.EnsureFileDescriptorLimit(limit); err != nil {
		slog.Error("error setting process file descriptor limit", "limit", limit, "err", err)
	}

	data, err := util.Load(*monitorsPath)
	if err != nil {
		slog.Error("error loading monitor URLs", "path", *monitorsPath, "err", err)
		os.Exit(1)
	}
	slog.Info("loaded monitors", "count", len(data.Monitors), "path", *monitorsPath)
	monitorsByUrl := make(map[string]*util.Monitor, len(data.Monitors))
	for i := range data.Monitors {
		m := data.Monitors[i]
		monitorsByUrl[m.TargetUrl] = &m
	}

	pending := make(chan *util.Monitor)
	complete := make(chan *util.Result)

	// Start pollers which receive Monitor instances and send Result instances
	for i := 0; i < *numPollers; i++ {
		go poll.Poller(i, pending, complete, *pollTimeout)
	}
	// Start a single publisher which receives Result instances and publishes them
	// as Prometheus metrics
	go publish.Publisher(complete, *env)

	http.Handle("/metrics", promhttp.Handler())
	go func(addr string) {
		if err := http.ListenAndServe(addr, nil); err != nil {
			slog.Error("error listening for metrics", "addr", addr, "err", err)
			os.Exit(1)
		}
	}(*listenAddress)

	// Send monitors to the `pending` channel now instead of waiting for the
	// first tick
	sendMonitors(monitorsByUrl, pending)

	// Whenever the ticker fires, send all monitor URLs in the map to the
	// `pending` channel.
	pollTicker := time.Tick(*pollPeriod)
	for range pollTicker {
		sent, elapsed := sendMonitors(monitorsByUrl, pending)
		if elapsed.Milliseconds() > pollPeriod.Milliseconds() {
			slog.Warn("sending monitors to pending channel took longer than pollPeriod", "count", sent, "elapsed", elapsed, "pollPeriod", *pollPeriod)
		}
	}
}

func sendMonitors(monitors map[string]*util.Monitor, destination chan *util.Monitor) (int, time.Duration) {
	slog.Debug("sending monitors to pending queue", "count", len(monitors))
	start := time.Now()
	for _, v := range monitors {
		m := v
		destination <- m
	}
	return len(monitors), time.Since(start)
}
