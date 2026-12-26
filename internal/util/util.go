// SPDX-FileCopyrightText: 2021 Eric R. Rath
// SPDX-License-Identifier: MPL-2.0

package util

import (
	"log/slog"
	"syscall"
)

func EnsureFileDescriptorLimit(limit uint64) error {
	var rLimit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &rLimit); err != nil {
		return err
	}
	if rLimit.Cur >= limit {
		slog.Debug("file descriptor limits already sufficient", "want", limit, "have", rLimit)
		return nil
	}
	slog.Info("file descriptor limits insufficient", "want", limit, "have", rLimit)
	// each poll will require two network accesses: 1) DSN lookup, and 2) HTTP request
	rLimit.Cur = limit
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &rLimit); err != nil {
		return err
	}
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &rLimit); err != nil {
		return err
	}
	slog.Info("updated file descriptor limits", "limit", rLimit)
	return nil
}
