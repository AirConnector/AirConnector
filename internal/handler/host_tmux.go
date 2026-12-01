package handler

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"airconnector/internal/service"
)

func (h *HostHandler) ListTmuxSessions(c *gin.Context) {
	hostID, ok := pathID(c)
	if !ok {
		return
	}
	user := currentUser(c)
	host, err := h.SSH.LoadHost(user.ID, hostID)
	if err != nil {
		if isNoRows(err) {
			writeError(c, http.StatusNotFound, "主机不存在")
			return
		}
		writeInternalError(c, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 12*time.Second)
	defer cancel()
	client, err := h.SSH.Dial(ctx, host)
	if err != nil {
		writeError(c, http.StatusBadGateway, err.Error())
		return
	}
	defer client.Close()
	sessions, err := service.ListTmuxSessions(ctx, client)
	if err != nil {
		writeError(c, http.StatusBadGateway, "读取 tmux 会话失败: "+err.Error())
		return
	}
	c.JSON(http.StatusOK, sessions)
}

func (h *HostHandler) DeleteTmuxSession(c *gin.Context) {
	hostID, ok := pathID(c)
	if !ok {
		return
	}
	name := strings.TrimSpace(c.Param("name"))
	if !service.TmuxSessionNamePattern.MatchString(name) {
		writeError(c, http.StatusBadRequest, "非法 tmux 会话名称")
		return
	}
	user := currentUser(c)
	host, err := h.SSH.LoadHost(user.ID, hostID)
	if err != nil {
		if isNoRows(err) {
			writeError(c, http.StatusNotFound, "主机不存在")
			return
		}
		writeInternalError(c, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 12*time.Second)
	defer cancel()
	client, err := h.SSH.Dial(ctx, host)
	if err != nil {
		writeError(c, http.StatusBadGateway, err.Error())
		return
	}
	defer client.Close()
	command := "tmux -L airconn kill-session -t " + service.ShellQuote(name)
	output, err := service.ExecSSH(ctx, client, command, 5*time.Second)
	if err != nil {
		message := strings.TrimSpace(string(output))
		if message == "" {
			message = err.Error()
		}
		writeError(c, http.StatusBadGateway, "删除 tmux 会话失败: "+message)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "挂起会话已删除"})
}
