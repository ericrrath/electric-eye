// SPDX-FileCopyrightText: 2021 Eric R. Rath
// SPDX-License-Identifier: MPL-2.0

// Package publish provides types and functions that publish Prometheus Metrics
// describing the polling results.
package publish

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/ericrrath/electric-eye/internal/util"
	"github.com/prometheus/client_golang/prometheus"
)

type Metrics struct {
	Up        prometheus.Gauge
	Time      prometheus.Gauge
	CertValid prometheus.Gauge
}

func (m *Metrics) set(result *util.Result) error {
	if result.Success {
		m.Up.Set(1)
	} else {
		m.Up.Set(0)
	}
	m.Time.Set(float64(result.ResponseTime.Milliseconds()))
	if result.SSLValidityDays > 0 {
		if m.CertValid == nil {
			return fmt.Errorf("sslValidityDays %d, but CertValid is nil for %v", result.SSLValidityDays, m)
		}
		m.CertValid.Set(float64(result.SSLValidityDays))
	}
	return nil
}

// Publisher reads results from the in channel, looks up or registers metrics as necessary,
// and sets their values.  Because this func maintains the map of target URLs to the associated
// metrics, we expect only one invocation of this func.
func Publisher(in <-chan *util.Result, env string) {
	metricsByUrl := make(map[string]*Metrics)
	for r := range in {
		m := metricsByUrl[r.Target]
		if m == nil {
			labels := map[string]string{"url": r.Target}
			if len(env) > 0 {
				labels["env"] = env
			}
			up := prometheus.NewGauge(prometheus.GaugeOpts{Namespace: "electric_eye", Name: "up", ConstLabels: labels, Help: "1 if the target is up, 0 if not"})
			prometheus.MustRegister(up)
			responseTime := prometheus.NewGauge(prometheus.GaugeOpts{Namespace: "electric_eye", Name: "response_time", ConstLabels: labels, Help: "HTTP response time in milliseconds (time to response headers, or until request failure)"})
			prometheus.MustRegister(responseTime)
			m = &Metrics{Up: up, Time: responseTime}
			if strings.HasPrefix(r.Target, "https") {
				certValidDays := prometheus.NewGauge(prometheus.GaugeOpts{Namespace: "electric_eye", Name: "cert_valid_days", ConstLabels: labels, Help: "Remaining validity of the leaf TLS certificate in whole days"})
				prometheus.MustRegister(certValidDays)
				m.CertValid = certValidDays
			}
			metricsByUrl[r.Target] = m
		}
		if err := m.set(r); err != nil {
			slog.Error("error setting metric values", "target", r.Target, "err", err)
		}
	}
}
