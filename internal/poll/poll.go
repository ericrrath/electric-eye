// SPDX-FileCopyrightText: 2021 Eric R. Rath
// SPDX-License-Identifier: MPL-2.0

// Package poll provides logic to send requests to URLs, and report the results.
package poll

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/ericrrath/electric-eye/internal/util"
	"github.com/go-resty/resty/v2"
)

// Poller listens on the in channel, and for each Monitor received, checks its target URL
// and sends a Result to the out channel
func Poller(id int, in <-chan *util.Monitor, out chan<- *util.Result, timeout time.Duration) {
	// Disable keep-alives to avoid accumulating too many idle connections
	transport := http.Transport{
		DisableKeepAlives: true,
	}
	httpClient := http.Client{
		Transport: &transport,
		Timeout:   timeout,
	}
	client := resty.NewWithClient(&httpClient)
	client.SetHeader("User-Agent", "electric-eye")
	client.SetRedirectPolicy(resty.NoRedirectPolicy())
	for mon := range in {
		now := time.Now()
		r := util.Result{Target: mon.TargetUrl, RequestTime: now}
		method := http.MethodGet
		if mon.Method == http.MethodHead {
			method = http.MethodHead
		}
		slog.Debug("polling", "method", method, "url", mon.TargetUrl)
		resp, err := client.R().Execute(method, mon.TargetUrl)
		if resp != nil {
			r.ResponseTime = resp.Time()
			switch resp.StatusCode() {
			case http.StatusOK:
				r.Success = true
			default:
				slog.Debug("unsuccessful status code", "url", mon.TargetUrl, "statusCode", resp.StatusCode())
				r.Success = false
			}
			// only consider the first non-CA cert when checking how many days of validity remain
			// and remember that err would have been non-nil if the cert had expired (i.e. we only
			// expect to find valid certs here)
			if resp.RawResponse != nil && resp.RawResponse.TLS != nil {
				for _, cert := range resp.RawResponse.TLS.PeerCertificates {
					if !cert.IsCA {
						r.SSLValidityDays = int(cert.NotAfter.Sub(now).Hours() / 24)
						break
					}
				}
			}
		}
		if err != nil {
			slog.Debug("error on request", "url", mon.TargetUrl, "err", err)
			// TODO: find a cleaner way to check for this error
			if strings.Contains(err.Error(), "too many open files") {
				slog.Warn("polling request failed; might need to reduce number of pollers", "url", mon.TargetUrl, "err", err)
			}
		}
		slog.Debug("poller processed result", "pollerID", id, "result", r)
		out <- &r
	}
}
