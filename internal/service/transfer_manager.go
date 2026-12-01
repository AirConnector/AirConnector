package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"

	"airconnector/internal/model"
)

const (
	ServerTransferRunning  = "running"
	ServerTransferDone     = "done"
	ServerTransferError    = "error"
	ServerTransferCanceled = "canceled"
)

type ServerTransfer struct {
	ID           string    `json:"id"`
	SourceHostID int64     `json:"source_host_id"`
	DestHostID   int64     `json:"dest_host_id"`
	SourcePath   string    `json:"source_path"`
	DestDir      string    `json:"dest_dir"`
	Status       string    `json:"status"`
	LoadedBytes  int64     `json:"loaded_bytes"`
	TotalBytes   int64     `json:"total_bytes"`
	Error        string    `json:"error,omitempty"`
	StartedAt    time.Time `json:"started_at"`
	FinishedAt   time.Time `json:"finished_at,omitempty"`
}

type serverTransferTask struct {
	mu     sync.Mutex
	info   ServerTransfer
	cancel context.CancelFunc
	userID int64
}

func (t *serverTransferTask) snapshot() ServerTransfer {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.info
}

func (t *serverTransferTask) update(fn func(*ServerTransfer)) {
	t.mu.Lock()
	fn(&t.info)
	t.mu.Unlock()
}

// ServerTransferManager runs in-process, server-to-server SFTP copies. The data
// path never passes through the browser or local disk.
type ServerTransferManager struct {
	pool  *SFTPPool
	mu    sync.Mutex
	tasks map[string]*serverTransferTask
}

func NewServerTransferManager(pool *SFTPPool) *ServerTransferManager {
	return &ServerTransferManager{pool: pool, tasks: make(map[string]*serverTransferTask)}
}

func (m *ServerTransferManager) Start(
	userID int64,
	srcHost, dstHost model.Host,
	srcPath, dstDir string,
) (ServerTransfer, error) {
	srcPath = path.Clean(srcPath)
	dstDir = path.Clean(dstDir)
	if !path.IsAbs(srcPath) || !path.IsAbs(dstDir) {
		return ServerTransfer{}, errors.New("源路径和目标目录必须是绝对路径")
	}
	if strings.ContainsAny(srcPath+dstDir, "\x00\r\n") {
		return ServerTransfer{}, errors.New("路径包含非法字符")
	}

	id, err := randomTransferID()
	if err != nil {
		return ServerTransfer{}, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	task := &serverTransferTask{
		userID: userID,
		cancel: cancel,
		info: ServerTransfer{
			ID:           id,
			SourceHostID: srcHost.ID,
			DestHostID:   dstHost.ID,
			SourcePath:   srcPath,
			DestDir:      dstDir,
			Status:       ServerTransferRunning,
			StartedAt:    time.Now(),
		},
	}

	m.mu.Lock()
	m.pruneLocked(time.Now())
	m.tasks[id] = task
	m.mu.Unlock()

	go m.run(ctx, task, srcHost, dstHost)
	return task.snapshot(), nil
}

func (m *ServerTransferManager) Get(userID int64, id string) (ServerTransfer, bool) {
	m.mu.Lock()
	task, ok := m.tasks[id]
	m.mu.Unlock()
	if !ok || task.userID != userID {
		return ServerTransfer{}, false
	}
	return task.snapshot(), true
}

func (m *ServerTransferManager) Cancel(userID int64, id string) (ServerTransfer, bool) {
	m.mu.Lock()
	task, ok := m.tasks[id]
	m.mu.Unlock()
	if !ok || task.userID != userID {
		return ServerTransfer{}, false
	}
	task.cancel()
	return task.snapshot(), true
}

func (m *ServerTransferManager) run(ctx context.Context, task *serverTransferTask, srcHost, dstHost model.Host) {
	src, releaseSrc, err := m.pool.Get(ctx, task.userID, srcHost)
	if err != nil {
		m.finish(task, err)
		return
	}
	defer releaseSrc()

	dst, releaseDst, err := m.pool.Get(ctx, task.userID, dstHost)
	if err != nil {
		m.finish(task, err)
		return
	}
	defer releaseDst()

	srcPath := task.info.SourcePath
	destDir := task.info.DestDir
	srcInfo, err := src.Stat(srcPath)
	if err != nil {
		m.finish(task, fmt.Errorf("读取源路径失败: %w", err))
		return
	}
	destinationRoot := path.Join(destDir, path.Base(srcPath))
	// Compare the physical endpoint, not the host row ID: two host entries can
	// point at the same server, and copying a directory into itself would
	// recurse forever.
	if samePhysicalHost(srcHost, dstHost) {
		if destinationRoot == srcPath || strings.HasPrefix(destinationRoot, srcPath+"/") {
			m.finish(task, errors.New("目标路径不能是源目录本身或位于源目录内"))
			return
		}
		if srcPath == "/" || strings.HasPrefix(destDir, srcPath+"/") {
			m.finish(task, errors.New("目标目录不能位于源目录内"))
			return
		}
	}
	if err := dst.MkdirAll(destDir); err != nil {
		m.finish(task, fmt.Errorf("创建目标目录失败: %w", err))
		return
	}

	if srcInfo.IsDir() {
		total, err := measureRemotePath(src, srcPath)
		if err != nil {
			m.finish(task, fmt.Errorf("统计源目录失败: %w", err))
			return
		}
		task.update(func(info *ServerTransfer) { info.TotalBytes = total })
		if err := dst.MkdirAll(destinationRoot); err != nil {
			m.finish(task, fmt.Errorf("创建目标目录失败: %w", err))
			return
		}
		if err := copyDirectory(ctx, task, src, dst, srcPath, destinationRoot); err != nil {
			m.finish(task, err)
			return
		}
	} else {
		task.update(func(info *ServerTransfer) { info.TotalBytes = srcInfo.Size() })
		if err := copyRemoteFile(ctx, task, src, dst, srcPath, destinationRoot, srcInfo.Mode().Perm()); err != nil {
			m.finish(task, err)
			return
		}
	}
	m.finish(task, nil)
}

func (m *ServerTransferManager) finish(task *serverTransferTask, err error) {
	task.update(func(info *ServerTransfer) {
		info.FinishedAt = time.Now()
		switch {
		case err == nil:
			info.Status = ServerTransferDone
			info.LoadedBytes = info.TotalBytes
		case errors.Is(err, context.Canceled):
			info.Status = ServerTransferCanceled
			info.Error = "传输已取消"
		default:
			info.Status = ServerTransferError
			info.Error = err.Error()
		}
	})
}

func (m *ServerTransferManager) pruneLocked(now time.Time) {
	for id, task := range m.tasks {
		info := task.snapshot()
		if !info.FinishedAt.IsZero() && now.Sub(info.FinishedAt) > time.Hour {
			delete(m.tasks, id)
		}
	}
}

func randomTransferID() (string, error) {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// samePhysicalHost reports whether two host rows target the same server and
// login, which is the condition that makes self-copy recursion possible.
func samePhysicalHost(a, b model.Host) bool {
	return strings.EqualFold(a.Host, b.Host) && a.Port == b.Port && a.Username == b.Username
}

func measureRemotePath(client *sftp.Client, remotePath string) (int64, error) {
	info, err := client.Stat(remotePath)
	if err != nil {
		return 0, err
	}
	if !info.IsDir() {
		return info.Size(), nil
	}
	entries, err := client.ReadDir(remotePath)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, entry := range entries {
		size, err := measureRemotePath(client, path.Join(remotePath, entry.Name()))
		if err != nil {
			return 0, err
		}
		total += size
	}
	return total, nil
}

func copyDirectory(
	ctx context.Context,
	task *serverTransferTask,
	src, dst *sftp.Client,
	srcDir, dstDir string,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	entries, err := src.ReadDir(srcDir)
	if err != nil {
		return fmt.Errorf("读取源目录失败: %w", err)
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		srcPath := path.Join(srcDir, entry.Name())
		dstPath := path.Join(dstDir, entry.Name())
		if entry.IsDir() {
			if err := dst.MkdirAll(dstPath); err != nil {
				return fmt.Errorf("创建目录失败: %w", err)
			}
			if err := copyDirectory(ctx, task, src, dst, srcPath, dstPath); err != nil {
				return err
			}
			continue
		}
		if !entry.Mode().IsRegular() {
			continue
		}
		if err := copyRemoteFile(ctx, task, src, dst, srcPath, dstPath, entry.Mode().Perm()); err != nil {
			return err
		}
	}
	return nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
	onRead func(int64)
}

func (r *contextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.reader.Read(buffer)
	if n > 0 && r.onRead != nil {
		r.onRead(int64(n))
	}
	return n, err
}

func copyRemoteFile(
	ctx context.Context,
	task *serverTransferTask,
	src, dst *sftp.Client,
	srcPath, dstPath string,
	mode os.FileMode,
) error {
	source, err := src.Open(srcPath)
	if err != nil {
		return fmt.Errorf("打开源文件 %s 失败: %w", srcPath, err)
	}
	defer source.Close()

	if err := dst.MkdirAll(path.Dir(dstPath)); err != nil {
		return fmt.Errorf("创建目标父目录失败: %w", err)
	}
	target, err := dst.OpenFile(dstPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return fmt.Errorf("创建目标文件 %s 失败: %w", dstPath, err)
	}
	reader := &contextReader{
		ctx:    ctx,
		reader: source,
		onRead: func(n int64) {
			task.update(func(info *ServerTransfer) { info.LoadedBytes += n })
		},
	}
	_, copyErr := io.CopyBuffer(target, reader, make([]byte, 64*1024))
	closeErr := target.Close()
	if copyErr != nil {
		return fmt.Errorf("传输 %s 失败: %w", srcPath, copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("关闭目标文件 %s 失败: %w", dstPath, closeErr)
	}
	_ = dst.Chmod(dstPath, mode)
	return nil
}
