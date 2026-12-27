// SPDX-FileCopyrightText: 2021 Eric R. Rath
// SPDX-License-Identifier: MPL-2.0

// Package fetch provides logic to fetch URLs to monitor from UptimeRobot.
package fetch

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	UptimeRobotAPIURL = "https://api.uptimerobot.com/v2/getMonitors"
	Interval          = 1 * time.Second
	Timeout           = 30 * time.Second
)

type Pagination struct {
	Offset int
	Limit  int
	Total  int
}

type Monitor struct {
	URL string
}

type GetMonitorsResponse struct {
	Pagination Pagination
	Monitors   []Monitor
}

// Fetching the URLs to be monitored from UptimeRobot is easy; finding the best way
// to add them to the map of monitors has been difficult.  Keep in mind that
// UptimeRobot API enforces a constraint: you can only fetch 50 monitors per
// request, not more.
//
// Initialy I tried fetching a batch of URLs, then sending each URL one by one to
// the `found` channel (i.e. `chan string`).  This worked fine until the map of
// monitors was large enough that polling all of them took longer than a poll tick
// (default 1m).  At that point, only monitor could be added to the map during each
// poll cycle.
//
// Next I tried changing `found` to `chan[] string`, and sending each batch of 50
// (or less for the final batch).  This worked better, but was still subject to the
// same consequence that only batch could be added per poll cycle.
//
// So now I'm fetching *all* the URLs to be monitored (w/ as many requests as
// necessary), and sending them to the `found` channel in one (very) large batch.
func Fetch(uptimeRobotAPIKey string, out chan<- []string) (count int, err error) {
	client := &http.Client{Timeout: Timeout}

	var offset int
	var urls []string
	for {
		form := url.Values{}
		form.Set("api_key", uptimeRobotAPIKey)
		form.Set("format", "json")
		form.Set("limit", "50")
		form.Set("offset", strconv.Itoa(offset))

		req, err := http.NewRequest(http.MethodPost, UptimeRobotAPIURL, strings.NewReader(form.Encode()))
		if err != nil {
			return count, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Cache-Control", "no-cache")

		resp, err := client.Do(req)
		if err != nil {
			return count, err
		}
		if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			return count, fmt.Errorf("unexpected status code from UptimeRobot: %d", resp.StatusCode)
		}
		var responseObj GetMonitorsResponse
		decodeErr := json.NewDecoder(resp.Body).Decode(&responseObj)
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if decodeErr != nil {
			return count, decodeErr
		}
		slog.Debug("received monitors from UptimeRobot", "count", len(responseObj.Monitors), "offset", responseObj.Pagination.Offset, "total", responseObj.Pagination.Total)
		for _, m := range responseObj.Monitors {
			urls = append(urls, m.URL)
			count++
		}
		offset += len(responseObj.Monitors)
		if offset >= responseObj.Pagination.Total {
			break
		}
		time.Sleep(Interval)
	}
	out <- urls

	return count, nil
}
