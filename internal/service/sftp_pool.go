package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"airconnector/internal/model"
)

type sftpEntry struct {
	mu       sync.Mutex
	client   *sftp.Client
	ssh      *ssh.Client
	active   int
	lastUsed time.Time
	ready    chan struct{}
	initErr  error
}

// SFTPPool reuses SFTP sessions per user and host. Each checkout must call the
// returned release function. Idle sessions are closed after the configured TTL.
type SFTPPool struct {
	dialer *SSHClient
	idle   time.Duration

	mu      sync.Mutex
	entries map[string]*sftpEntry
	stop    chan struct{}
	once    sync.Once
}

func NewSFTPPool(dialer *SSHClient, idle time.Duration) *SFTPPool {
	pool := &SFTPPool{
		dialer:  dialer,
		idle:    idle,
		entries: make(map[string]*sftpEntry),
		stop:    make(chan struct{}),
	}
	go pool.reap()
	return pool
}

func poolKey(userID, hostID int64) string {
	return fmt.Sprintf("%d:%d", userID, hostID)
}

// Get checks out an SFTP client. The release function must be called when the
// operation completes.
func (p *SFTPPool) Get(ctx context.Context, userID int64, host model.Host) (*sftp.Client, func(), error) {
	client, _, release, err := p.checkout(ctx, userID, host)
	return client, release, err
}

// GetSSH checks out both the SFTP client and its underlying SSH client. This is
// used for commands such as tar/chmod that need an SSH exec channel.
func (p *SFTPPool) GetSSH(ctx context.Context, userID int64, host model.Host) (*sftp.Client, *ssh.Client, func(), error) {
	return p.checkout(ctx, userID, host)
}

func (p *SFTPPool) checkout(ctx context.Context, userID int64, host model.Host) (*sftp.Client, *ssh.Client, func(), error) {
	return p.checkoutWithRetry(ctx, userID, host, true)
}

func (p *SFTPPool) checkoutWithRetry(ctx context.Context, userID int64, host model.Host, allowRetry bool) (*sftp.Client, *ssh.Client, func(), error) {
	key := poolKey(userID, host.ID)

	p.mu.Lock()
	entry, exists := p.entries[key]
	creator := false
	if !exists {
		entry = &sftpEntry{ready: make(chan struct{}), lastUsed: time.Now()}
		p.entries[key] = entry
		creator = true
	}
	p.mu.Unlock()

	if creator {
		sshClient, err := p.dialer.Dial(ctx, host)
		if err == nil {
			var sftpClient *sftp.Client
			sftpClient, err = sftp.NewClient(sshClient)
			if err != nil {
				_ = sshClient.Close()
			} else {
				entry.mu.Lock()
				entry.ssh = sshClient
				entry.client = sftpClient
				entry.lastUsed = time.Now()
				entry.mu.Unlock()
			}
		}

		entry.mu.Lock()
		entry.initErr = err
		close(entry.ready)
		entry.mu.Unlock()

		if err != nil {
			p.mu.Lock()
			if p.entries[key] == entry {
				delete(p.entries, key)
			}
			p.mu.Unlock()
			return nil, nil, nil, fmt.Errorf("建立 SFTP 会话失败: %w", err)
		}
	} else {
		select {
		case <-entry.ready:
		case <-ctx.Done():
			return nil, nil, nil, ctx.Err()
		}
	}

	entry.mu.Lock()
	if entry.initErr != nil {
		err := entry.initErr
		entry.mu.Unlock()
		return nil, nil, nil, fmt.Errorf("建立 SFTP 会话失败: %w", err)
	}
	if entry.client == nil || entry.ssh == nil {
		entry.mu.Unlock()
		return nil, nil, nil, errors.New("SFTP 会话不可用")
	}
	// Hold a checkout while probing so a concurrent reaper cannot close the
	// entry underneath us, but perform the network round-trip without holding
	// entry.mu: a half-open TCP connection must not wedge every other waiter.
	entry.active++
	client := entry.client
	sshClient := entry.ssh
	entry.mu.Unlock()

	// Detached idle connections can look alive locally long after the SSH
	// transport died. A cheap SFTP round-trip detects that before handing the
	// client to a handler; a failed check invalidates and rebuilds once.
	healthDone := make(chan error, 1)
	go func() { _, healthErr := client.Stat("/"); healthDone <- healthErr }()
	healthTimeout := time.After(10 * time.Second)
	var healthErr error
	select {
	case healthErr = <-healthDone:
	case <-healthTimeout:
		healthErr = errors.New("SFTP 健康检查超时")
	case <-ctx.Done():
		healthErr = ctx.Err()
	}
	if healthErr != nil {
		entry.mu.Lock()
		entry.active--
		entry.mu.Unlock()
		p.invalidateEntry(key, entry)
		if allowRetry {
			return p.checkoutWithRetry(ctx, userID, host, false)
		}
		return nil, nil, nil, fmt.Errorf("SFTP 会话已失效: %w", healthErr)
	}
	entry.mu.Lock()
	entry.lastUsed = time.Now()
	entry.mu.Unlock()

	var releaseOnce sync.Once
	release := func() {
		releaseOnce.Do(func() {
			entry.mu.Lock()
			entry.active--
			entry.lastUsed = time.Now()
			entry.mu.Unlock()
		})
	}
	return client, sshClient, release, nil
}

func (p *SFTPPool) Invalidate(userID, hostID int64) {
	key := poolKey(userID, hostID)
	p.mu.Lock()
	entry, ok := p.entries[key]
	if ok {
		delete(p.entries, key)
	}
	p.mu.Unlock()
	if ok {
		closeSFTPEntry(entry)
	}
}

// InvalidateUser closes every pooled connection of one user, e.g. when the
// account is disabled or deleted.
func (p *SFTPPool) InvalidateUser(userID int64) {
	prefix := fmt.Sprintf("%d:", userID)
	p.mu.Lock()
	entries := make([]*sftpEntry, 0)
	for key, entry := range p.entries {
		if strings.HasPrefix(key, prefix) {
			delete(p.entries, key)
			entries = append(entries, entry)
		}
	}
	p.mu.Unlock()
	for _, entry := range entries {
		closeSFTPEntry(entry)
	}
}

func (p *SFTPPool) invalidateEntry(key string, expected *sftpEntry) {
	p.mu.Lock()
	current, ok := p.entries[key]
	if ok && current == expected {
		delete(p.entries, key)
	}
	p.mu.Unlock()
	if ok && current == expected {
		closeSFTPEntry(expected)
	}
}

func closeSFTPEntry(entry *sftpEntry) {
	entry.mu.Lock()
	client := entry.client
	sshClient := entry.ssh
	entry.client = nil
	entry.ssh = nil
	entry.mu.Unlock()
	if client != nil {
		_ = client.Close()
	}
	if sshClient != nil {
		_ = sshClient.Close()
	}
}

func (p *SFTPPool) Close() {
	p.once.Do(func() { close(p.stop) })
	p.mu.Lock()
	entries := p.entries
	p.entries = make(map[string]*sftpEntry)
	p.mu.Unlock()

	for _, entry := range entries {
		entry.mu.Lock()
		if entry.client != nil {
			_ = entry.client.Close()
		}
		if entry.ssh != nil {
			_ = entry.ssh.Close()
		}
		entry.mu.Unlock()
	}
}

func (p *SFTPPool) reap() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-p.stop:
			return
		case now := <-ticker.C:
			p.mu.Lock()
			for key, entry := range p.entries {
				entry.mu.Lock()
				idle := entry.active == 0 && now.Sub(entry.lastUsed) >= p.idle
				var client *sftp.Client
				var sshClient *ssh.Client
				if idle {
					delete(p.entries, key)
					client = entry.client
					sshClient = entry.ssh
					entry.client = nil
					entry.ssh = nil
				}
				entry.mu.Unlock()
				if idle {
					if client != nil {
						_ = client.Close()
					}
					if sshClient != nil {
						_ = sshClient.Close()
					}
				}
			}
			p.mu.Unlock()
		}
	}
}
