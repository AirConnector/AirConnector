package service

import (
	"context"
	"errors"
	"fmt"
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

func (p *SFTPPool) Get(ctx context.Context, userID int64, host model.Host) (*sftp.Client, func(), error) {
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
			return nil, nil, fmt.Errorf("建立 SFTP 会话失败: %w", err)
		}
	} else {
		select {
		case <-entry.ready:
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
	}

	entry.mu.Lock()
	if entry.initErr != nil {
		err := entry.initErr
		entry.mu.Unlock()
		return nil, nil, fmt.Errorf("建立 SFTP 会话失败: %w", err)
	}
	if entry.client == nil {
		entry.mu.Unlock()
		return nil, nil, errors.New("SFTP 会话不可用")
	}
	entry.active++
	entry.lastUsed = time.Now()
	client := entry.client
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
	return client, release, nil
}

func (p *SFTPPool) Invalidate(userID, hostID int64) {
	key := poolKey(userID, hostID)
	p.mu.Lock()
	entry, ok := p.entries[key]
	if ok {
		delete(p.entries, key)
	}
	p.mu.Unlock()
	if !ok {
		return
	}
	entry.mu.Lock()
	if entry.client != nil {
		_ = entry.client.Close()
	}
	if entry.ssh != nil {
		_ = entry.ssh.Close()
	}
	entry.mu.Unlock()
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
				if idle {
					delete(p.entries, key)
				}
				entry.mu.Unlock()
				if idle {
					if entry.client != nil {
						_ = entry.client.Close()
					}
					if entry.ssh != nil {
						_ = entry.ssh.Close()
					}
				}
			}
			p.mu.Unlock()
		}
	}
}
