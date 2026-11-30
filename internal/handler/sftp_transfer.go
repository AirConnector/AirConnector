package handler

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

type serverTransferRequest struct {
	SourceHostID int64  `json:"src_host_id"`
	SrcPath      string `json:"src_path"`
	DestHostID   int64  `json:"dst_host_id"`
	DestDir      string `json:"dst_dir"`
}

func (h *SFTPHandler) StartServerTransfer(c *gin.Context) {
	var req serverTransferRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	if req.SourceHostID <= 0 || req.DestHostID <= 0 {
		writeError(c, http.StatusBadRequest, "源主机和目标主机不能为空")
		return
	}
	srcPath, err := cleanRemoteAbsolute(req.SrcPath, "src_path")
	if err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}
	dstDir, err := cleanRemoteAbsolute(req.DestDir, "dst_dir")
	if err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}
	user := currentUser(c)
	srcHost, err := h.SSH.LoadHost(user.ID, req.SourceHostID)
	if err != nil {
		if isNoRows(err) {
			writeError(c, http.StatusNotFound, "源主机不存在")
			return
		}
		writeInternalError(c, err)
		return
	}
	dstHost, err := h.SSH.LoadHost(user.ID, req.DestHostID)
	if err != nil {
		if isNoRows(err) {
			writeError(c, http.StatusNotFound, "目标主机不存在")
			return
		}
		writeInternalError(c, err)
		return
	}
	task, err := h.Transfers.Start(user.ID, srcHost, dstHost, srcPath, dstDir)
	if err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"task_id": task.ID, "task": task})
}

func (h *SFTPHandler) GetServerTransfer(c *gin.Context) {
	taskID := strings.TrimSpace(c.Param("taskId"))
	if taskID == "" {
		writeError(c, http.StatusBadRequest, "任务 ID 不能为空")
		return
	}
	user := currentUser(c)
	task, ok := h.Transfers.Get(user.ID, taskID)
	if !ok {
		writeError(c, http.StatusNotFound, "传输任务不存在")
		return
	}
	c.JSON(http.StatusOK, task)
}

func (h *SFTPHandler) CancelServerTransfer(c *gin.Context) {
	taskID := strings.TrimSpace(c.Param("taskId"))
	if taskID == "" {
		writeError(c, http.StatusBadRequest, "任务 ID 不能为空")
		return
	}
	user := currentUser(c)
	task, ok := h.Transfers.Cancel(user.ID, taskID)
	if !ok {
		writeError(c, http.StatusNotFound, "传输任务不存在")
		return
	}
	c.JSON(http.StatusOK, task)
}
