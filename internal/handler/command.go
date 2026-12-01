package handler

import (
	"database/sql"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"

	"airconnector/internal/model"
)

type CommandHandler struct {
	DB *sql.DB
}

type commandRequest struct {
	IsShared    bool             `json:"is_shared"`
	Title       string           `json:"title"`
	Content     string           `json:"content"`
	Description string           `json:"description"`
	Targets     []model.OSTarget `json:"targets"`
}

var (
	osNamePattern    = regexp.MustCompile(`^[a-z0-9*][a-z0-9._*-]{0,63}$`)
	osVersionPattern = regexp.MustCompile(`^[A-Za-z0-9*][A-Za-z0-9._*-]{0,63}$`)
)

func (h *CommandHandler) List(c *gin.Context) {
	scope := strings.ToLower(strings.TrimSpace(c.DefaultQuery("scope", "personal")))
	if scope != "personal" && scope != "shared" {
		writeError(c, http.StatusBadRequest, "scope 必须为 personal 或 shared")
		return
	}
	user := currentUser(c)

	query := `
		SELECT id, user_id, is_shared, title, content, description, created_at, updated_at
		FROM commands WHERE is_shared = 1`
	args := []any{}
	if scope == "personal" {
		query = `
			SELECT id, user_id, is_shared, title, content, description, created_at, updated_at
			FROM commands WHERE is_shared = 0 AND user_id = ?`
		args = append(args, user.ID)
	}
	query += " ORDER BY updated_at DESC, id DESC"

	rows, err := h.DB.Query(query, args...)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	defer rows.Close()

	commands, err := h.scanCommands(rows)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	c.JSON(http.StatusOK, commands)
}

func (h *CommandHandler) Match(c *gin.Context) {
	scope := strings.ToLower(strings.TrimSpace(c.DefaultQuery("scope", "personal")))
	if scope != "personal" && scope != "shared" {
		writeError(c, http.StatusBadRequest, "scope 必须为 personal 或 shared")
		return
	}
	user := currentUser(c)
	osName := strings.ToLower(strings.TrimSpace(c.Query("os_name")))
	osVersion := strings.TrimSpace(c.Query("os_version"))

	query := `
		SELECT id, user_id, is_shared, title, content, description, created_at, updated_at
		FROM commands c WHERE is_shared = ?`
	args := []any{0}
	if scope == "shared" {
		args[0] = 1
	} else {
		query += " AND user_id = ?"
		args = append(args, user.ID)
	}

	if osName != "" {
		if osVersion != "" {
			query += ` AND EXISTS (
				SELECT 1 FROM command_os_targets t
				WHERE t.command_id = c.id
				  AND (t.os_name = ? OR t.os_name = '*')
				  AND (t.os_version = ? OR t.os_version = '*' OR ? LIKE t.os_version || '.%')
			)`
			args = append(args, osName, osVersion, osVersion)
		} else {
			query += ` AND EXISTS (
				SELECT 1 FROM command_os_targets t
				WHERE t.command_id = c.id AND (t.os_name = ? OR t.os_name = '*')
			)`
			args = append(args, osName)
		}
	} else if osVersion != "" {
		query += ` AND EXISTS (
			SELECT 1 FROM command_os_targets t
			WHERE t.command_id = c.id
			  AND (t.os_version = ? OR t.os_version = '*' OR ? LIKE t.os_version || '.%')
		)`
		args = append(args, osVersion, osVersion)
	}
	query += " ORDER BY updated_at DESC, id DESC"

	rows, err := h.DB.Query(query, args...)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	defer rows.Close()

	commands, err := h.scanCommands(rows)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	c.JSON(http.StatusOK, commands)
}

func (h *CommandHandler) Create(c *gin.Context) {
	user := currentUser(c)
	var req commandRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	if err := normalizeCommandRequest(&req); err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}
	if req.IsShared && user.Role != "admin" {
		writeError(c, http.StatusForbidden, "只有管理员可以维护共享指令")
		return
	}

	tx, err := h.DB.Begin()
	if err != nil {
		writeInternalError(c, err)
		return
	}
	defer tx.Rollback()

	shared := 0
	if req.IsShared {
		shared = 1
	}
	result, err := tx.Exec(`
		INSERT INTO commands (user_id, is_shared, title, content, description)
		VALUES (?, ?, ?, ?, ?)`,
		user.ID, shared, req.Title, req.Content, req.Description,
	)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	id, _ := result.LastInsertId()
	if err := insertTargets(tx, id, req.Targets); err != nil {
		writeInternalError(c, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeInternalError(c, err)
		return
	}

	command, err := h.loadCommand(id)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	c.JSON(http.StatusCreated, command)
}

func (h *CommandHandler) Update(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	user := currentUser(c)
	allowed, shared, err := h.canMutate(id, user.ID, user.Role)
	if err != nil {
		if isNoRows(err) {
			writeError(c, http.StatusNotFound, "指令不存在")
			return
		}
		writeInternalError(c, err)
		return
	}
	if !allowed {
		writeError(c, http.StatusForbidden, "无权修改该指令")
		return
	}

	var req commandRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	if err := normalizeCommandRequest(&req); err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}
	// Scope is immutable through the update endpoint.
	req.IsShared = shared

	tx, err := h.DB.Begin()
	if err != nil {
		writeInternalError(c, err)
		return
	}
	defer tx.Rollback()

	result, err := tx.Exec(`
		UPDATE commands SET title = ?, content = ?, description = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND (user_id = ? OR is_shared = 1)`,
		req.Title, req.Content, req.Description, id, user.ID)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		writeError(c, http.StatusNotFound, "指令不存在")
		return
	}
	if _, err := tx.Exec("DELETE FROM command_os_targets WHERE command_id = ?", id); err != nil {
		writeInternalError(c, err)
		return
	}
	if err := insertTargets(tx, id, req.Targets); err != nil {
		writeInternalError(c, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeInternalError(c, err)
		return
	}

	command, err := h.loadCommand(id)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	c.JSON(http.StatusOK, command)
}

func (h *CommandHandler) Delete(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	user := currentUser(c)
	allowed, _, err := h.canMutate(id, user.ID, user.Role)
	if err != nil {
		if isNoRows(err) {
			writeError(c, http.StatusNotFound, "指令不存在")
			return
		}
		writeInternalError(c, err)
		return
	}
	if !allowed {
		writeError(c, http.StatusForbidden, "无权删除该指令")
		return
	}
	if _, err := h.DB.Exec(
		"DELETE FROM commands WHERE id = ? AND (user_id = ? OR is_shared = 1)", id, user.ID,
	); err != nil {
		writeInternalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "指令已删除"})
}

func (h *CommandHandler) canMutate(commandID, userID int64, role string) (bool, bool, error) {
	var ownerID int64
	var shared int
	err := h.DB.QueryRow("SELECT user_id, is_shared FROM commands WHERE id = ?", commandID).Scan(&ownerID, &shared)
	if err != nil {
		return false, false, err
	}
	if shared == 1 {
		return role == "admin", true, nil
	}
	return ownerID == userID, false, nil
}

func normalizeCommandRequest(req *commandRequest) error {
	req.Title = strings.TrimSpace(req.Title)
	req.Content = strings.TrimRight(req.Content, "\r\n")
	req.Description = strings.TrimSpace(req.Description)

	if req.Title == "" {
		return fmt.Errorf("请填写指令名称")
	}
	if len([]rune(req.Title)) > 120 {
		return fmt.Errorf("指令名称不能超过 120 个字符")
	}
	if strings.TrimSpace(req.Content) == "" {
		return fmt.Errorf("请填写指令内容")
	}
	if len(req.Content) > 64*1024 {
		return fmt.Errorf("指令内容不能超过 64KB")
	}
	if len([]rune(req.Description)) > 1000 {
		return fmt.Errorf("说明不能超过 1000 个字符")
	}
	if len(req.Targets) == 0 {
		return fmt.Errorf("请至少选择一个适配系统")
	}
	if len(req.Targets) > 64 {
		return fmt.Errorf("适配系统最多 64 项")
	}

	seen := make(map[string]struct{}, len(req.Targets))
	targets := make([]model.OSTarget, 0, len(req.Targets))
	for _, target := range req.Targets {
		osName := strings.ToLower(strings.TrimSpace(target.OSName))
		osVersion := strings.TrimSpace(target.OSVersion)
		if !osNamePattern.MatchString(osName) {
			return fmt.Errorf("无效的系统标识: %s", target.OSName)
		}
		if !osVersionPattern.MatchString(osVersion) {
			return fmt.Errorf("无效的系统版本: %s", target.OSVersion)
		}
		key := osName + "::" + osVersion
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		targets = append(targets, model.OSTarget{OSName: osName, OSVersion: osVersion})
	}
	req.Targets = targets
	return nil
}

func insertTargets(tx *sql.Tx, commandID int64, targets []model.OSTarget) error {
	for _, target := range targets {
		if _, err := tx.Exec(
			"INSERT INTO command_os_targets (command_id, os_name, os_version) VALUES (?, ?, ?)",
			commandID, target.OSName, target.OSVersion,
		); err != nil {
			return err
		}
	}
	return nil
}

func (h *CommandHandler) scanCommands(rows *sql.Rows) ([]model.Command, error) {
	commands := make([]model.Command, 0)
	ids := make([]int64, 0)
	for rows.Next() {
		var command model.Command
		var shared int
		if err := rows.Scan(
			&command.ID, &command.UserID, &shared, &command.Title,
			&command.Content, &command.Description, &command.CreatedAt, &command.UpdatedAt,
		); err != nil {
			return nil, err
		}
		command.IsShared = shared != 0
		command.Targets = []model.OSTarget{}
		commands = append(commands, command)
		ids = append(ids, command.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Release the single SQLite connection before loading target rows.
	if err := rows.Close(); err != nil {
		return nil, err
	}

	for i, id := range ids {
		targets, err := h.loadTargets(id)
		if err != nil {
			return nil, err
		}
		commands[i].Targets = targets
	}
	return commands, nil
}

func (h *CommandHandler) loadTargets(commandID int64) ([]model.OSTarget, error) {
	rows, err := h.DB.Query(
		"SELECT id, os_name, os_version FROM command_os_targets WHERE command_id = ? ORDER BY os_name, os_version",
		commandID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	targets := make([]model.OSTarget, 0)
	for rows.Next() {
		var target model.OSTarget
		if err := rows.Scan(&target.ID, &target.OSName, &target.OSVersion); err != nil {
			return nil, err
		}
		targets = append(targets, target)
	}
	return targets, rows.Err()
}

func (h *CommandHandler) loadCommand(id int64) (model.Command, error) {
	var command model.Command
	var shared int
	err := h.DB.QueryRow(`
		SELECT id, user_id, is_shared, title, content, description, created_at, updated_at
		FROM commands WHERE id = ?`, id,
	).Scan(
		&command.ID, &command.UserID, &shared, &command.Title,
		&command.Content, &command.Description, &command.CreatedAt, &command.UpdatedAt,
	)
	if err != nil {
		return model.Command{}, err
	}
	command.IsShared = shared != 0
	targets, err := h.loadTargets(id)
	if err != nil {
		return model.Command{}, err
	}
	command.Targets = targets
	return command, nil
}
