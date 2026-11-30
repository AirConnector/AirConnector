package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// ShellQuote safely wraps an arbitrary string as a single POSIX shell argument.
func ShellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

// ExecSSH executes a non-interactive command on an existing SSH connection with
// cancellation and a hard timeout.
func ExecSSH(ctx context.Context, client *ssh.Client, command string, timeout time.Duration) ([]byte, error) {
	session, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	defer session.Close()

	type result struct {
		output []byte
		err    error
	}
	done := make(chan result, 1)
	go func() {
		output, runErr := session.CombinedOutput(command)
		done <- result{output: output, err: runErr}
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		_ = session.Close()
		return nil, ctx.Err()
	case <-timer.C:
		_ = session.Close()
		return nil, fmt.Errorf("远程命令执行超时（%s）", timeout)
	case got := <-done:
		return got.output, got.err
	}
}

// SendKeepalive sends the OpenSSH keepalive request with a bounded response
// time. The SSH client may be shared by multiple channels.
func SendKeepalive(client *ssh.Client, timeout time.Duration) error {
	type result struct {
		ok  bool
		err error
	}
	done := make(chan result, 1)
	go func() {
		ok, _, err := client.SendRequest("keepalive@openssh.com", true, nil)
		done <- result{ok: ok, err: err}
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-timer.C:
		return errors.New("keepalive 超时")
	case got := <-done:
		if got.err != nil {
			return got.err
		}
		// OpenSSH commonly replies with a failure status for the unknown
		// keepalive@openssh.com request while the connection is still healthy.
		// Only transport errors or timeouts count as keepalive failures.
		_ = got.ok
		return nil
	}
}

type MetricsInfo struct {
	Load        []float64 `json:"load"`
	MemUsedMB   int64     `json:"mem_used_mb"`
	MemTotalMB  int64     `json:"mem_total_mb"`
	DiskPercent int       `json:"disk_percent"`
}

// CollectMetrics runs one compound read-only command and parses load, memory
// and root filesystem usage.
func CollectMetrics(ctx context.Context, client *ssh.Client) (MetricsInfo, error) {
	const metricsCommand = "cat /proc/loadavg 2>/dev/null; echo '__AC_MEM__'; grep -E '^(MemTotal|MemAvailable):' /proc/meminfo 2>/dev/null; echo '__AC_DISK__'; df -P / 2>/dev/null | tail -n 1"
	output, err := ExecSSH(ctx, client, metricsCommand, 5*time.Second)
	if err != nil {
		return MetricsInfo{}, err
	}
	return ParseMetrics(string(output))
}

func ParseMetrics(raw string) (MetricsInfo, error) {
	var info MetricsInfo
	parts := strings.Split(raw, "__AC_MEM__")
	if len(parts) != 2 {
		return info, errors.New("无法解析负载输出")
	}
	loadFields := strings.Fields(strings.TrimSpace(parts[0]))
	if len(loadFields) < 3 {
		return info, errors.New("无法解析 loadavg")
	}
	for i := 0; i < 3; i++ {
		value, err := strconv.ParseFloat(loadFields[i], 64)
		if err != nil {
			return info, fmt.Errorf("无法解析 loadavg: %w", err)
		}
		info.Load = append(info.Load, value)
	}

	memAndDisk := strings.Split(parts[1], "__AC_DISK__")
	if len(memAndDisk) != 2 {
		return info, errors.New("无法解析内存/磁盘输出")
	}

	var totalKB, availableKB int64
	for _, line := range strings.Split(memAndDisk[0], "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		value, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch strings.TrimSuffix(fields[0], ":") {
		case "MemTotal":
			totalKB = value
		case "MemAvailable":
			availableKB = value
		}
	}
	if totalKB <= 0 || availableKB < 0 {
		return info, errors.New("无法解析 meminfo")
	}
	info.MemTotalMB = totalKB / 1024
	info.MemUsedMB = (totalKB - availableKB) / 1024

	diskFields := strings.Fields(strings.TrimSpace(memAndDisk[1]))
	if len(diskFields) < 5 {
		return info, errors.New("无法解析 df 输出")
	}
	percent, err := strconv.Atoi(strings.TrimSuffix(diskFields[4], "%"))
	if err != nil {
		return info, fmt.Errorf("无法解析磁盘使用率: %w", err)
	}
	info.DiskPercent = percent
	return info, nil
}
